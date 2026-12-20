package webapi

import (
	"context"
	"time"
)

// Draft is an event draft's data: an ask's reply while its Session's
// turn still streams it, under the reply's transcript key; at is when
// the worker wrote the body sent (a later write of the same body is not
// sent again).
type Draft struct {
	Key    string    `json:"key"`
	Author string    `json:"author"`
	Body   string    `json:"body"`
	At     time.Time `json:"at"`
}

// sendDrafts sends each ask draft of the task whose body changed since
// it was last sent (every one, on a stream's first read), and returns
// how many. A draft gone (its reply recorded) is not announced: its
// reply's entry is; it is forgotten, so one written again is sent.
func (s *stream) sendDrafts(ctx context.Context) (int, error) {
	ctx, cancel := context.WithTimeout(ctx, streamReadTimeout)
	defer cancel()
	drafts, err := s.api.cfg.Store.AskDrafts(ctx, s.key)
	if err != nil {
		return 0, err
	}
	last := s.drafts
	s.drafts = make(map[string]string, len(drafts))
	sent := 0
	for _, d := range drafts {
		if body, ok := last[d.Key]; ok && body == d.Body {
			s.drafts[d.Key] = body
			continue
		}
		if err := s.send(EventDraft, "", Draft{Key: d.Key, Author: d.Author, Body: d.Body, At: d.At.UTC()}); err != nil {
			return sent, err
		}
		s.drafts[d.Key] = d.Body
		sent++
	}
	return sent, nil
}
