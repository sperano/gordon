package adapter_test

import (
	"bytes"
	"os"
	"path/filepath"
	"testing"
)

// webGoldens is the web app's copy of the adapters' golden files, which
// its run view renders in its tests (web/src/run/dev/fixtures.ts).
const webGoldens = "../../../web/src/run/dev/goldens"

// TestWebGoldensMatchAdapters keeps the web app's copies of the golden
// files equal to the adapters' own, so the run view is tested on what the
// adapters emit: after `go test ./internal/podlog/adapter/<runner>/
// -update`, copy the file to <webGoldens>/<runner>-<name>.
func TestWebGoldensMatchAdapters(t *testing.T) {
	t.Parallel()
	own, err := filepath.Glob("*/testdata/*.golden.json")
	if err != nil {
		t.Fatal(err)
	}
	copies, err := filepath.Glob(filepath.Join(webGoldens, "*.golden.json"))
	if err != nil {
		t.Fatal(err)
	}
	if len(own) == 0 || len(own) != len(copies) {
		t.Fatalf("%d adapter golden files, %d web copies", len(own), len(copies))
	}
	for _, path := range own {
		runner := filepath.Dir(filepath.Dir(path))
		want, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		got, err := os.ReadFile(filepath.Join(webGoldens, runner+"-"+filepath.Base(path)))
		if err != nil {
			t.Errorf("%s: %v", path, err)
			continue
		}
		if !bytes.Equal(got, want) {
			t.Errorf("%s: the web copy differs", path)
		}
	}
}
