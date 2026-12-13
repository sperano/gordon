package buildtask

import (
	"strings"
	"testing"

	"github.com/sperano/gordon/internal/store"
)

// The hashes below are the first 8 hex digits of
// printf '%s\0%s\0%s' <image> <id> <attempt> | sha256sum: the names
// Hollingsworth's image_build_task.py task_name computes.
func TestTaskName(t *testing.T) {
	cases := []struct {
		image, id string
		attempt   int
		want      string
	}{
		{"puckdb", "push-0123456789ab", 1, "img-puckdb-push-0123456789ab-26fb7bb1"},
		// Attempt 0 is attempt 1, as the store counts it.
		{"puckdb", "push-0123456789ab", 0, "img-puckdb-push-0123456789ab-26fb7bb1"},
		{"puckdb", "push-0123456789ab", 2, "img-puckdb-push-0123456789ab-dc77a84d"},
		{"Gordon", "Req-1", 1, "img-gordon-req-1-8c93433a"},
		// 4 + 19 + 1 + 30 + 9 = 63: the image is cut, the id and hash kept.
		{"abcdefghijklmnopqrst", "012345678901234567890123456789", 1,
			"img-abcdefghijklmnopqrs-012345678901234567890123456789-bddcfb3e"},
		{"abcdefghijklmnopqrst", "012345678901234567890123456789", 12,
			"img-abcdefghijklmnopqrs-012345678901234567890123456789-a48c04eb"},
		// A cut landing on a dash drops it.
		{"abcdefghijklmnopqr-tu", "012345678901234567890123456789", 1,
			"img-abcdefghijklmnopqr-012345678901234567890123456789-656e3e02"},
	}
	for _, c := range cases {
		got, err := TaskName(store.ImageBuild{Image: c.image, ID: c.id, Attempt: c.attempt})
		if err != nil || got != c.want {
			t.Errorf("TaskName(%s, %s, %d) = %q, %v, want %q", c.image, c.id, c.attempt, got, err, c.want)
		}
	}
}

// Image and id may both hold dashes: builds whose readable parts join to
// the same text still get distinct names.
func TestTaskNameKeepsBuildsWithTheSameReadablePartApart(t *testing.T) {
	cases := map[string][2]store.ImageBuild{
		"attempt-like id": {{Image: "app", ID: "p1-a2", Attempt: 1}, {Image: "app", ID: "p1", Attempt: 2}},
		"dash moved":      {{Image: "gordon", ID: "app-1", Attempt: 1}, {Image: "gordon-app", ID: "1", Attempt: 1}},
		"cut image": {{Image: "abcdefghijklmnopqrst", ID: "012345678901234567890123456789", Attempt: 1},
			{Image: "abcdefghijklmnopqrsu", ID: "012345678901234567890123456789", Attempt: 1}},
	}
	for name, c := range cases {
		a, errA := TaskName(c[0])
		b, errB := TaskName(c[1])
		if errA != nil || errB != nil || a == b {
			t.Errorf("%s: TaskName = %q, %v and %q, %v, want two names", name, a, errA, b, errB)
		}
	}
}

func TestTaskNameRefusesAnIDLeavingNoRoomForTheImage(t *testing.T) {
	id := strings.Repeat("a", maxNameLength-len(namePrefix)-len("-")-len("-")-hashLength)
	_, err := TaskName(store.ImageBuild{Image: "gordon", ID: id, Attempt: 1})
	want := `task name of build "` + id + `" attempt 1 would exceed 63 characters`
	if err == nil || err.Error() != want {
		t.Fatalf("err = %v, want %s", err, want)
	}
}

func TestTaskNameRefusesANonDNSLabel(t *testing.T) {
	_, err := TaskName(store.ImageBuild{Image: "my_image", ID: "r1", Attempt: 1})
	if err == nil || err.Error() != `task name "img-my_image-r1-9250537d" is not a DNS label` {
		t.Fatalf("err = %v", err)
	}
}
