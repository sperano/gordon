package store_test

import (
	"testing"

	"github.com/sperano/gordon/internal/route"
	"github.com/sperano/gordon/internal/store"
	"github.com/sperano/gordon/internal/store/storetest"
)

// reviewKeyOf is the request key of review 77, the one the inline
// comments below were posted in.
const reviewKeyOf = "github/sperano/gordon/r/77"

// TestTranscriptReadsNameTheReviewer: a Gordon review's verdict, and an
// inline comment posted in it (recorded before the verdict, as GitHub may
// deliver it), read with the check the verdict line names; an inline
// comment whose review is unrecorded, or recorded as no verdict, a review
// naming no check and a plain comment read with none, through
// TaskTranscript, RecentTranscript and EntriesByKey.
func TestTranscriptReadsNameTheReviewer(t *testing.T) {
	s, _ := storetest.Open(t)
	if _, err := s.SyncTasks(ctx, []store.TaskRow{taskRow(transcriptTask, store.StatusReview)}, nil); err != nil {
		t.Fatal(err)
	}
	gordonID, _, err := s.TaskByVikunjaID(ctx, transcriptTask)
	if err != nil {
		t.Fatal(err)
	}
	gh := func(key string, kind store.TranscriptKind, author, body, review string) store.TranscriptEntry {
		return store.TranscriptEntry{TaskID: transcriptTask, Key: key, Source: store.SourceGitHub, Kind: kind,
			Author: author, Body: body, ReviewKey: review}
	}
	const bot = "gordon-cole-ai[bot]"
	recorded := []store.TranscriptEntry{
		gh("github/sperano/gordon/l/1", store.KindAgentReply, bot, "**Suggestion** main.go:20", reviewKeyOf),
		gh(reviewKeyOf, store.KindReviewVerdict, bot, "**Review verdict: suggestions** (review/idiomatic-go)\n\n1 finding.", ""),
		gh("github/sperano/gordon/l/2", store.KindAgentReply, bot, "orphan", "github/sperano/gordon/r/78"),
		gh("github/sperano/gordon/r/79", store.KindOwnerMessage, "eric", "**Review verdict: approve** (review/pr-challenger)", ""),
		gh("github/sperano/gordon/l/3", store.KindAgentReply, bot, "under the owner's review", "github/sperano/gordon/r/79"),
		gh("github/sperano/gordon/r/80", store.KindReviewVerdict, "cubic-dev-ai[bot]", "**1 issue found**", ""),
		gh("github/sperano/gordon/c/4", store.KindAgentReply, bot, "**Review verdict: approve** (review/pr-challenger)", ""),
	}
	for i, e := range recorded {
		completeWith(t, s, "rv"+string(rune('a'+i)), route.Decision{Outcome: route.Ignore},
			store.Transcript{Entries: []store.TranscriptEntry{e}})
	}
	want := []string{"review/idiomatic-go", "review/idiomatic-go", "", "", "", "", ""}
	check := func(read string, recs []store.TranscriptRecord) {
		t.Helper()
		if len(recs) != len(want) {
			t.Fatalf("%s: %d records, want %d", read, len(recs), len(want))
		}
		for i, r := range recs {
			if r.Reviewer != want[i] || r.Key != recorded[i].Key {
				t.Errorf("%s %d: key %q reviewer %q, want %q %q", read, i, r.Key, r.Reviewer, recorded[i].Key, want[i])
			}
		}
	}
	_, page, err := s.TaskTranscript(ctx, gordonID, 0, 10)
	if err != nil {
		t.Fatal(err)
	}
	check("TaskTranscript", page)
	recent, err := s.RecentTranscript(ctx, transcriptTask, nil, 10)
	if err != nil {
		t.Fatal(err)
	}
	check("RecentTranscript", recent.Entries)
	keys := make([]string, len(recorded))
	for i, e := range recorded {
		keys[i] = e.Key
	}
	byKey, err := s.EntriesByKey(ctx, keys)
	if err != nil {
		t.Fatal(err)
	}
	check("EntriesByKey", byKey)
}

// TestLastMessageNamesItsReviewer: a task's last message, an inline
// comment of a Gordon review, reads with the review's check.
func TestLastMessageNamesItsReviewer(t *testing.T) {
	s, _ := storetest.Open(t)
	if _, err := s.SyncTasks(ctx, []store.TaskRow{taskRow(transcriptTask, store.StatusReview)}, nil); err != nil {
		t.Fatal(err)
	}
	gordonID, _, err := s.TaskByVikunjaID(ctx, transcriptTask)
	if err != nil {
		t.Fatal(err)
	}
	completeWith(t, s, "lm", route.Decision{Outcome: route.Ignore}, store.Transcript{Entries: []store.TranscriptEntry{
		{TaskID: transcriptTask, Key: reviewKeyOf, Source: store.SourceGitHub, Kind: store.KindReviewVerdict,
			Author: "gordon-cole-ai[bot]", Body: "**Review verdict: blocking** (review/pr-challenger)"},
		{TaskID: transcriptTask, Key: "github/sperano/gordon/l/1", Source: store.SourceGitHub, Kind: store.KindAgentReply,
			Author: "gordon-cole-ai[bot]", Body: "**Blocking** x.go:1", ReviewKey: reviewKeyOf},
	}})
	last, err := s.LastMessages(ctx, []int64{gordonID})
	if err != nil || len(last) != 1 {
		t.Fatalf("LastMessages = %+v, %v; want one", last, err)
	}
	if e := last[0].Entry; e.Key != "github/sperano/gordon/l/1" || e.Reviewer != "review/pr-challenger" {
		t.Fatalf("last message key %q reviewer %q, want the inline comment of review/pr-challenger", e.Key, e.Reviewer)
	}
}
