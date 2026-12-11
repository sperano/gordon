package asklane

import (
	"context"
	"encoding/json"
	"reflect"
	"testing"
	"time"

	"github.com/sperano/gordon/internal/action"
	"github.com/sperano/gordon/internal/kelos"
	"github.com/sperano/gordon/internal/route"
	"github.com/sperano/gordon/internal/store"
)

// sessionsByName serves Sessions by name, each ready on its own pod.
type sessionsByName struct{ fakeKelos }

func (f *sessionsByName) GetSession(_ context.Context, name string) (kelos.Session, error) {
	s := readySession()
	s.Metadata.Name, s.Status.PodName = name, name+"-0"
	return s, nil
}

// fanOutAction is the ask-session action of a fan-out to Session name
// on variant, as route.cmdFanOut makes it.
func fanOutAction(t *testing.T, name, variant string) action.Action {
	t.Helper()
	s := spec
	s.Variant = variant
	raw, err := json.Marshal(s)
	if err != nil {
		t.Fatal(err)
	}
	a := action.New(action.AskSession, action.KelosSession(route.KelosNamespace, name), askValue)
	a.Detail = string(raw)
	return a
}

// TestFanOutAsksEachSessionOnItsOwn pins per-Session routing: two asks
// of one fan-out (same task, same command key) each reach their own
// Session's pod under that Session's lock, each with its own request
// id journal, and each reply is recorded under its own key, authored by
// its Session's agent; executed again, neither is posted twice.
func TestFanOutAsksEachSessionOnItsOwn(t *testing.T) {
	rts := map[string]*fakeRuntime{"ask-gordon-0": {onMessage: answer("t-1", StatusCompleted)},
		"ask-gordon-gpt-0": {onMessage: answer("t-9", StatusCompleted)}}
	st := &fakeStore{gordonIDs: map[int64]int64{2077: gordonTask}}
	var dialed []string
	ex := &Executor{Kelos: &sessionsByName{}, Store: st, BusyDelay: busyDelay, Now: func() time.Time { return at },
		Dial: func(ctx context.Context, pod string) (Stream, error) {
			dialed = append(dialed, pod)
			rts[pod].ctx = ctx
			return rts[pod], nil
		}}
	asks := []action.Action{fanOutAction(t, "ask-gordon", "claude-opus"), fanOutAction(t, "ask-gordon-gpt", "gpt-sol")}
	if asks[0].Key == asks[1].Key {
		t.Fatalf("one key %s for two Sessions", asks[0].Key)
	}
	for range 2 {
		for _, a := range asks {
			if err := ex.Execute(context.Background(), a); err != nil {
				t.Fatal(err)
			}
		}
	}
	if want := []string{"ask-gordon-0", "ask-gordon-gpt-0"}; !reflect.DeepEqual(dialed, want) {
		t.Errorf("dialed %v, want %v (each once: the second pass finds the replies)", dialed, want)
	}
	if want := []string{"kelos-session/kelos-agents/ask-gordon", "kelos-session/kelos-agents/ask-gordon-gpt"}; !reflect.DeepEqual(st.locks, want) {
		t.Errorf("locks %v, want %v", st.locks, want)
	}
	want := []store.TranscriptEntry{
		{TaskID: 2077, Key: "ask/ask-gordon/" + askValue, Source: store.SourceGordon, Kind: store.KindAgentReply,
			Author: "claude-opus", Detail: ReplyDetail, Ref: "ask-gordon", Body: "First.\n\nSecond."},
		{TaskID: 2077, Key: "ask/ask-gordon-gpt/" + askValue, Source: store.SourceGordon, Kind: store.KindAgentReply,
			Author: "gpt-sol", Detail: ReplyDetail, Ref: "ask-gordon-gpt", Body: "First.\n\nSecond."}}
	if !reflect.DeepEqual(st.entries, want) {
		t.Errorf("entries %+v\nwant %+v", st.entries, want)
	}
}
