package upstream

import (
	"errors"
	"fmt"
	"net/http"
	"reflect"
	"strconv"
	"strings"
	"testing"
	"time"
)

func TestVikunjaAttachments(t *testing.T) {
	var pages []string
	c, o := client(t, ProviderVikunja, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/tasks/5/attachments" {
			t.Errorf("path %s", r.URL.Path)
		}
		pages = append(pages, r.URL.Query().Get("page"))
		fmt.Fprint(w, `[{"id":3,"task_id":5,"file":{"name":"shot.png","mime":"image/png","size":1234},
			"created":"2026-12-01T10:00:00Z","created_by":{"id":1,"username":"eric"}},
			{"id":4,"task_id":5,"file":{"name":"a.txt","mime":"text/plain","size":2},
			"created":"2026-12-01T11:00:00Z"}]`)
	})
	got, err := Vikunja{c}.Attachments(ctx, 5)
	want := []Attachment{{ID: 3, Name: "shot.png", Mime: "image/png", Size: 1234,
		Created: time.Date(2026, 12, 1, 10, 0, 0, 0, time.UTC), Author: "eric"},
		{ID: 4, Name: "a.txt", Mime: "text/plain", Size: 2, Created: time.Date(2026, 12, 1, 11, 0, 0, 0, time.UTC)}}
	if err != nil || !reflect.DeepEqual(got, want) {
		t.Fatalf("Attachments = %+v, %v; want %+v", got, err, want)
	}
	// The end is a page with nothing new, never a short page.
	if !reflect.DeepEqual(pages, []string{"1", "2"}) || !reflect.DeepEqual(o.results, []string{"vikunja/ok", "vikunja/ok"}) {
		t.Fatalf("pages %v, observed %v", pages, o.results)
	}
}

func TestVikunjaAttachmentsFollowsFullPages(t *testing.T) {
	var pages []string
	c, _ := client(t, ProviderVikunja, func(w http.ResponseWriter, r *http.Request) {
		page := r.URL.Query().Get("page")
		pages = append(pages, page)
		if page != "1" {
			fmt.Fprint(w, `[]`)
			return
		}
		items := make([]string, TaskPageSize)
		for i := range items {
			items[i] = fmt.Sprintf(`{"id":%d,"task_id":5,"file":{"name":"f"}}`, i+1)
		}
		fmt.Fprint(w, "["+strings.Join(items, ",")+"]")
	})
	got, err := Vikunja{c}.Attachments(ctx, 5)
	if err != nil || len(got) != TaskPageSize || !reflect.DeepEqual(pages, []string{"1", "2"}) {
		t.Fatalf("Attachments = %d, %v after pages %v", len(got), err, pages)
	}
}

func TestVikunjaAttachmentsStopsAtTheCeiling(t *testing.T) {
	reads := 0
	c, _ := client(t, ProviderVikunja, func(w http.ResponseWriter, _ *http.Request) {
		reads++
		items := make([]string, TaskPageSize)
		for i := range items {
			items[i] = fmt.Sprintf(`{"id":%d,"task_id":5}`, reads*TaskPageSize+i)
		}
		fmt.Fprint(w, "["+strings.Join(items, ",")+"]")
	})
	_, err := Vikunja{c}.Attachments(ctx, 5)
	if ClassOf(err) != Invalid || reads != MaxAttachments/TaskPageSize+1 ||
		!strings.Contains(err.Error(), fmt.Sprintf("more than %d", MaxAttachments)) {
		t.Fatalf("err %v after %d reads", err, reads)
	}
}

// attachmentServer serves task 5's attachments 1..n, pageSize a page (or
// per_page), the order rotated by one at each read when unstable (as an
// unordered query may), with the pagination header as Vikunja sets it.
func attachmentServer(t *testing.T, n, pageSize int, unstable bool) (*Client, *int) {
	t.Helper()
	reads := 0
	c, _ := client(t, ProviderVikunja, func(w http.ResponseWriter, r *http.Request) {
		size := pageSize
		if pp, err := strconv.Atoi(r.URL.Query().Get("per_page")); err == nil {
			size = pp
		}
		page, err := strconv.Atoi(r.URL.Query().Get("page"))
		if err != nil {
			t.Errorf("page %q", r.URL.Query().Get("page"))
		}
		ids := make([]int, n)
		for i := range ids {
			ids[i] = i + 1
			if unstable {
				ids[i] = (i+reads)%n + 1
			}
		}
		reads++
		w.Header().Set("x-pagination-total-pages", strconv.Itoa((n+size-1)/size))
		var items []string
		for i := (page - 1) * size; i < page*size && i < n; i++ {
			items = append(items, fmt.Sprintf(`{"id":%d,"task_id":5}`, ids[i]))
		}
		fmt.Fprint(w, "["+strings.Join(items, ",")+"]")
	})
	return c, &reads
}

// TestVikunjaAttachmentsWithASmallServerPage: a server page size below
// TaskPageSize loses nothing (a short page is no end).
func TestVikunjaAttachmentsWithASmallServerPage(t *testing.T) {
	const n, pageSize = 45, 20
	c, _ := attachmentServer(t, n, pageSize, false)
	got, err := Vikunja{c}.Attachments(ctx, 5)
	if err != nil || len(got) != n {
		t.Fatalf("Attachments = %d, %v; want %d", len(got), err, n)
	}
}

// TestVikunjaAttachmentCount: the count is the page count of a listing
// one a page, whatever the order; absent without the header.
func TestVikunjaAttachmentCount(t *testing.T) {
	c, _ := attachmentServer(t, 45, 20, true)
	if n, ok, err := (Vikunja{c}).AttachmentCount(ctx, 5); n != 45 || !ok || err != nil {
		t.Fatalf("AttachmentCount = %d, %v, %v", n, ok, err)
	}
	bare, _ := client(t, ProviderVikunja, func(w http.ResponseWriter, _ *http.Request) { fmt.Fprint(w, `[]`) })
	if n, ok, err := (Vikunja{bare}).AttachmentCount(ctx, 5); ok || err != nil || n != 0 {
		t.Fatalf("without the header = %d, %v, %v", n, ok, err)
	}
	bad, _ := client(t, ProviderVikunja, func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("x-pagination-total-pages", "x")
		fmt.Fprint(w, `[]`)
	})
	if _, _, err := (Vikunja{bad}).AttachmentCount(ctx, 5); ClassOf(err) != Invalid {
		t.Fatalf("a bad header: %v", err)
	}
}

func TestVikunjaAttachmentsRefusesAnotherTasksAttachment(t *testing.T) {
	c, o := client(t, ProviderVikunja, func(w http.ResponseWriter, _ *http.Request) {
		fmt.Fprint(w, `[{"id":3,"task_id":6}]`)
	})
	_, err := Vikunja{c}.Attachments(ctx, 5)
	if ClassOf(err) != Invalid || !reflect.DeepEqual(o.results, []string{"vikunja/invalid"}) {
		t.Fatalf("err %v, observed %v", err, o.results)
	}
}

func TestVikunjaAttachmentsRefusesBadTaskID(t *testing.T) {
	_, err := Vikunja{&Client{}}.Attachments(ctx, 0)
	if ClassOf(err) != Invalid {
		t.Fatalf("err %v", err)
	}
}

func TestVikunjaAttachmentContent(t *testing.T) {
	c, o := client(t, ProviderVikunja, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/tasks/5/attachments/3" || r.Header.Get("Accept") != "*/*" ||
			r.Header.Get("Authorization") != "Bearer test-token" {
			t.Errorf("request %s accept %q", r.URL, r.Header.Get("Accept"))
		}
		w.Header().Set("Content-Type", "image/png")
		w.Write([]byte("\x89PNG"))
	})
	body, ct, err := Vikunja{c}.AttachmentContent(ctx, 5, 3, 16)
	if err != nil || string(body) != "\x89PNG" || ct != "image/png" {
		t.Fatalf("AttachmentContent = %q, %q, %v", body, ct, err)
	}
	if !reflect.DeepEqual(o.results, []string{"vikunja/ok"}) {
		t.Fatalf("observed %v", o.results)
	}
}

func TestVikunjaAttachmentContentErrorStatusIsNotTooLarge(t *testing.T) {
	c, _ := client(t, ProviderVikunja, func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusBadRequest)
	})
	_, _, err := Vikunja{c}.AttachmentContent(ctx, 5, 3, 4)
	if ClassOf(err) != Invalid || errors.Is(err, ErrTooLarge) {
		t.Fatalf("err %v, want Invalid and not ErrTooLarge", err)
	}
}

func TestVikunjaAttachmentContentOverBudgetIsInvalid(t *testing.T) {
	c, o := client(t, ProviderVikunja, func(w http.ResponseWriter, _ *http.Request) {
		w.Write([]byte("12345"))
	})
	_, _, err := Vikunja{c}.AttachmentContent(ctx, 5, 3, 4)
	var e *Error
	if !errors.As(err, &e) || e.Class != Invalid || e.Path != "/tasks/5/attachments/3" ||
		!strings.Contains(err.Error(), "response over 4 bytes") || !errors.Is(err, ErrTooLarge) {
		t.Fatalf("err %v", err)
	}
	if !reflect.DeepEqual(o.results, []string{"vikunja/invalid"}) {
		t.Fatalf("observed %v", o.results)
	}
}

func TestVikunjaAttachmentContentNotFound(t *testing.T) {
	c, _ := client(t, ProviderVikunja, func(w http.ResponseWriter, _ *http.Request) {
		http.NotFound(w, nil)
	})
	_, _, err := Vikunja{c}.AttachmentContent(ctx, 5, 3, 4)
	if ClassOf(err) != NotFound {
		t.Fatalf("err %v", err)
	}
}

func TestVikunjaAttachmentContentRefusesBadArguments(t *testing.T) {
	for _, args := range [][3]int64{{0, 3, 4}, {5, 0, 4}, {5, 3, 0}} {
		_, _, err := Vikunja{&Client{}}.AttachmentContent(ctx, args[0], args[1], int(args[2]))
		if ClassOf(err) != Invalid {
			t.Errorf("%v: err %v", args, err)
		}
	}
}
