package profile

import "testing"

func TestValidateRunnersArchImages(t *testing.T) {
	cases := map[string]struct {
		images map[string]string
		want   string
	}{
		"none":        {nil, ""},
		"valid":       {map[string]string{"amd64": "img:1"}, ""},
		"empty arch":  {map[string]string{" ": "img:1"}, "runners: claude-code: arch_images contains an empty architecture"},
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
