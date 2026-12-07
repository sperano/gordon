package session

import "testing"

// TestIDIsTheTaskNameUUID: the ids are UUIDv5 of the task's name in
// Gordon's namespace, computed independently (Python's uuid.uuid5), so a
// change of namespace or name scheme, which would orphan every stored
// conversation, fails here.
func TestIDIsTheTaskNameUUID(t *testing.T) {
	for task, want := range map[int64]string{
		1:    "fa81274a-e640-5b5f-8f8d-54eda1d78a0d",
		5:    "7f7cff8a-386f-5c39-8d22-283d6fcd7f8f",
		2085: "e18df297-5f40-5a78-bd4a-a302818689a1",
	} {
		if got := ID(task); got != want {
			t.Errorf("ID(%d) = %s, want %s", task, got, want)
		}
	}
}
