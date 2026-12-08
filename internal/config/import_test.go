package config

import (
	"slices"
	"strings"
	"testing"
)

const testMaxAttachment = 1 << 20

func importEnv(t *testing.T) map[string]string {
	return map[string]string{
		"GORDON_DATABASE_URL_FILE":   file(t, "db", "postgres://owner:pw@db/gordon\n"),
		"GORDON_VIKUNJA_URL":         "https://vikunja.example/api/v1/",
		"GORDON_VIKUNJA_TOKEN_FILE":  file(t, "vt", "vtoken\n"),
		"GORDON_ROUTING_CONFIG_FILE": file(t, "routing.json", `{"version":"r-1"}`),
	}
}

func TestImportDefaultsToADryRun(t *testing.T) {
	c, err := LoadImport(envOf(importEnv(t)), nil, testMaxAttachment)
	if err != nil {
		t.Fatal(err)
	}
	if c.Flags.Write || c.Flags.Verify || c.Flags.Unrouted != UnroutedReport || c.Flags.Projects != nil ||
		c.Flags.MaxAttachmentBytes != testMaxAttachment {
		t.Fatalf("flags %+v, want a dry run reporting the unrouted projects", c.Flags)
	}
	if c.VikunjaURL != "https://vikunja.example/api/v1" || c.UpstreamTimeout != DefaultImportTimeout ||
		c.Backoff.Base != DefaultRetryBase || c.Routing.Version != "r-1" {
		t.Fatalf("config %+v", c)
	}
	if s := c.String(); strings.Contains(s, "vtoken") || strings.Contains(s, "pw") {
		t.Fatalf("settings %q name a secret", s)
	}
}

func TestImportFlags(t *testing.T) {
	args := []string{"--write", "--verify", "--unrouted=archive", "--project=a", "--project", "b", "--max-attachment-bytes=7",
		"--empty-archived-project=30", "--empty-archived-project", "31", "--accept-missing-attachments", "--accept-held"}
	f, err := ParseImportFlags(args, testMaxAttachment)
	if err != nil {
		t.Fatal(err)
	}
	if !f.Write || !f.Verify || f.Unrouted != UnroutedArchive || !slices.Equal(f.Projects, []string{"a", "b"}) ||
		f.MaxAttachmentBytes != 7 || !slices.Equal(f.EmptyArchived, []int64{30, 31}) ||
		!f.AcceptMissingAttachments || !f.AcceptHeld {
		t.Fatalf("flags %+v", f)
	}
}

func TestImportUnarchiveFlag(t *testing.T) {
	f, err := ParseImportFlags([]string{"--unarchive=5", "--unarchive", "6"}, testMaxAttachment)
	if err != nil || !slices.Equal(f.Unarchive, []int64{5, 6}) {
		t.Fatalf("flags %+v, %v", f, err)
	}
}

func TestImportRefusesBadFlags(t *testing.T) {
	for _, args := range [][]string{
		{"--unrouted=drop"}, {"--max-attachment-bytes=0"}, {"--project="}, {"extra"}, {"--nope"},
		{"--empty-archived-project=-1"}, {"--empty-archived-project=x"}, {"--unarchive=0"},
	} {
		if _, err := ParseImportFlags(args, testMaxAttachment); err == nil {
			t.Errorf("%v accepted", args)
		}
	}
}

func TestImportRequiresTheVikunjaReader(t *testing.T) {
	env := importEnv(t)
	delete(env, "GORDON_VIKUNJA_URL")
	delete(env, "GORDON_VIKUNJA_TOKEN_FILE")
	_, err := LoadImport(envOf(env), nil, testMaxAttachment)
	if err == nil || !strings.Contains(err.Error(), "GORDON_VIKUNJA_URL") ||
		!strings.Contains(err.Error(), "GORDON_VIKUNJA_TOKEN_FILE") {
		t.Fatalf("err = %v", err)
	}
}

func TestImportUnarchiveRunsAlone(t *testing.T) {
	for _, c := range []struct {
		args []string
		want string
	}{
		{[]string{"--unarchive=5", "--write"}, "--unarchive runs alone: no --write"},
		{[]string{"--verify", "--unarchive=5"}, "--unarchive runs alone: no --verify"},
		{[]string{"--unarchive=5", "--project=a", "--accept-held"}, "--unarchive runs alone: no --accept-held, --project"},
		{[]string{"--unarchive=5", "--unrouted=archive"}, "--unarchive runs alone: no --unrouted"},
		{[]string{"--unarchive=5", "--empty-archived-project=3", "--accept-missing-attachments",
			"--max-attachment-bytes=9"}, "--unarchive runs alone: no --accept-missing-attachments, " +
			"--empty-archived-project, --max-attachment-bytes"},
	} {
		if _, err := ParseImportFlags(c.args, testMaxAttachment); err == nil || err.Error() != c.want {
			t.Errorf("%v: %v, want %s", c.args, err, c.want)
		}
	}
}

func TestImportRefusesAnInvertedBackoff(t *testing.T) {
	env := importEnv(t)
	env["GORDON_RETRY_BASE"] = "1m"
	env["GORDON_RETRY_MAX"] = "1s"
	_, err := LoadImport(envOf(env), nil, testMaxAttachment)
	if err == nil || !strings.Contains(err.Error(), "GORDON_RETRY_MAX 1s is below GORDON_RETRY_BASE 1m0s") {
		t.Fatalf("err = %v", err)
	}
}
