package config

import (
	"strings"
	"testing"
)

func fonderieImportEnv(t *testing.T) map[string]string {
	return map[string]string{
		"GORDON_DATABASE_URL_FILE":          file(t, "db", "postgres://owner:pw@db/gordon\n"),
		"GORDON_FONDERIE_DATABASE_URL_FILE": file(t, "fdb", "postgres://reader:fpw@fdb/fonderie\n"),
	}
}

func TestFonderieImportDefaultsToADryRun(t *testing.T) {
	c, err := LoadFonderieImport(envOf(fonderieImportEnv(t)), nil)
	if err != nil {
		t.Fatal(err)
	}
	if c.Write || c.DatabaseURL != "postgres://owner:pw@db/gordon" ||
		c.FonderieDatabaseURL != "postgres://reader:fpw@fdb/fonderie" {
		t.Fatalf("config %+v, want a dry run with both URLs", c)
	}
	if s := c.String(); s != "write=false" {
		t.Fatalf("settings %q, want write=false", s)
	}
}

func TestFonderieImportWriteFlag(t *testing.T) {
	c, err := LoadFonderieImport(envOf(fonderieImportEnv(t)), []string{"--write"})
	if err != nil {
		t.Fatal(err)
	}
	if !c.Write || c.String() != "write=true" {
		t.Fatalf("config %+v (%s), want a write", c, c)
	}
}

func TestFonderieImportRefusesBadArguments(t *testing.T) {
	for _, c := range []struct {
		args []string
		want string
	}{
		{[]string{"--verify"}, "flag provided but not defined: -verify\n" + FonderieImportUsage},
		{[]string{"--write", "extra"}, `unexpected argument "extra"` + "\n" + FonderieImportUsage},
	} {
		_, err := LoadFonderieImport(envOf(fonderieImportEnv(t)), c.args)
		if err == nil || err.Error() != c.want {
			t.Errorf("%v: error %v, want %q", c.args, err, c.want)
		}
	}
}

func TestFonderieImportRequiresFonderiesURL(t *testing.T) {
	env := fonderieImportEnv(t)
	delete(env, "GORDON_FONDERIE_DATABASE_URL_FILE")
	_, err := LoadFonderieImport(envOf(env), nil)
	if err == nil || err.Error() != "GORDON_FONDERIE_DATABASE_URL_FILE is required" {
		t.Fatalf("error %v, want the fonderie URL required", err)
	}
	env = fonderieImportEnv(t)
	env["GORDON_FONDERIE_DATABASE_URL_FILE"] = file(t, "empty", "\n")
	if _, err = LoadFonderieImport(envOf(env), nil); err == nil || !strings.Contains(err.Error(), "is empty") {
		t.Fatalf("error %v, want an empty file refused", err)
	}
}
