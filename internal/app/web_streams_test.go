package app

import (
	"bufio"
	"fmt"
	"log/slog"
	"net/http"
	"strings"
	"testing"
	"testing/fstest"

	"github.com/sperano/gordon/internal/graph/graphtest"
	"github.com/sperano/gordon/internal/store"
	"github.com/sperano/gordon/internal/webapi"
)

// streamsTried bounds the streams the test opens looking for the first
// refusal: well above the API's stream slots.
const streamsTried = 64

// openStream opens task 1's event stream on the web listener at addr and
// returns its status, the stream left open until the test ends.
func openStream(t *testing.T, addr string) int {
	t.Helper()
	req, err := http.NewRequest(http.MethodGet, "http://"+addr+"/api/tasks/1/events", nil)
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set(webapi.OwnerHeader, "eric")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { resp.Body.Close() })
	if resp.StatusCode == http.StatusOK {
		if line, err := bufio.NewReader(resp.Body).ReadString('\n'); err != nil || line != "retry: 3000\n" {
			t.Fatalf("first line %q (%v), want the retry", line, err)
		}
	}
	return resp.StatusCode
}

func TestWebCountsTheStreamsRefusedForWantOfASlot(t *testing.T) {
	s := &graphtest.Store{Views: []store.TaskView{{ID: 1, Row: store.TaskRow{VikunjaID: 1001, Project: "gordon",
		Status: store.StatusRunning, Mode: store.ModeDo}}}}
	addrs, _ := runWebAPI(t, fstest.MapFS{"index.html": {Data: []byte(webIndex)}}, s, slog.New(slog.DiscardHandler))
	opened := 0
	for status := http.StatusOK; status == http.StatusOK; opened++ {
		if opened == streamsTried {
			t.Fatalf("%d streams opened, none refused", opened)
		}
		status = openStream(t, addrs[ServerWeb])
		if status != http.StatusOK && status != http.StatusServiceUnavailable {
			t.Fatalf("stream %d answered %d, want 200 or 503", opened+1, status)
		}
	}
	// The refused stream's 503 is flushed only once the timer's handler
	// returned, so its open count is already back down here.
	_, body := fetch(t, "http://"+addrs[ServerAdmin]+PathMetrics)
	for _, want := range []string{
		`gordon_web_streams_refused_total{route="task_events"} 1`,
		fmt.Sprintf(`gordon_web_streams_open{route="task_events"} %d`, opened-1),
	} {
		if !strings.Contains(body, want+"\n") {
			t.Errorf("metrics lack %s", want)
		}
	}
}
