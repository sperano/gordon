package profile

import (
	"encoding/json"
	"testing"
)

func TestValidateRunnersArchImages(t *testing.T) {
	cases := map[string]struct {
		images map[string]string
		want   string
	}{
		"none":        {nil, ""},
		"valid":       {map[string]string{"amd64": "img:1"}, ""},
		"empty arch":  {map[string]string{" ": "img:1"}, "runners: claude-code: arch_images contains an empty architecture"},
		"padded arch": {map[string]string{"amd64 ": "img:1"}, `runners: claude-code: arch_images architecture "amd64 " has leading or trailing whitespace`},
		"empty image": {map[string]string{"amd64": " "}, `runners: claude-code: arch_images "amd64" has an empty image`},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			cfg := Defaults()
			r := cfg.Runners["claude-code"]
			r.ArchImages = c.images
			cfg.Runners["claude-code"] = r
			err := cfg.ValidateRunners()
			if c.want == "" && err != nil || c.want != "" && (err == nil || err.Error() != c.want) {
				t.Fatalf("err = %v, want %q", err, c.want)
			}
		})
	}
}

func TestRunnerDecodesArchImages(t *testing.T) {
	var cfg Config
	if err := json.Unmarshal([]byte(`{"runners":{"claude-code":{"arch_images":{"amd64":"img:1"}}}}`), &cfg); err != nil {
		t.Fatal(err)
	}
	if got := cfg.Runners["claude-code"].ArchImages; len(got) != 1 || got["amd64"] != "img:1" {
		t.Fatalf("arch_images = %v, want amd64=img:1", got)
	}
}
