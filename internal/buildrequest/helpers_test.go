package buildrequest_test

import (
	"testing"

	"github.com/sperano/gordon/internal/buildcatalog"
)

// testCatalog has, for sperano/app: "web" (main and release, include
// web/**), "api" (main, exclude docs/**), "plain" (main, no patterns),
// "lab" (environment lab, on request only); "other" is of sperano/other.
const testCatalog = `{
  "web": {"repository": "sperano/app", "environment": "prod", "branches": ["main", "release"],
    "platforms": ["linux/amd64"],
    "onPush": {"branches": ["main", "release"], "coalesce": true, "filePatterns": {"include": ["web/**"]}}},
  "api": {"repository": "sperano/app", "environment": "prod", "branches": ["main"],
    "platforms": ["linux/amd64"],
    "onPush": {"branches": ["main"], "filePatterns": {"exclude": ["docs/**"]}}},
  "plain": {"repository": "sperano/app", "environment": "prod", "branches": ["main"],
    "platforms": ["linux/amd64"], "onPush": {"branches": ["main"]}},
  "lab": {"repository": "sperano/app", "environment": "lab", "branches": ["main"],
    "platforms": ["linux/amd64"]},
  "other": {"repository": "sperano/other", "environment": "prod", "branches": ["main"],
    "platforms": ["linux/amd64"], "onPush": {"branches": ["main"]}}
}`

func loadCatalog(t *testing.T) *buildcatalog.Catalog {
	t.Helper()
	c, err := buildcatalog.Load([]byte(testCatalog))
	if err != nil {
		t.Fatal(err)
	}
	return c
}

func names(images []buildcatalog.Image) []string {
	out := []string{}
	for _, img := range images {
		out = append(out, img.Name)
	}
	return out
}
