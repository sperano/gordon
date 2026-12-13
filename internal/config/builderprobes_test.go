package config

import (
	"maps"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// testBuildKitServers is a pool of two builders.
const testBuildKitServers = `{"linux/amd64":"tcp://bk-amd64:1234","linux/arm64":"tcp://bk-arm64:1234/"}`

// certDir is a directory holding every BuildKit certificate file, each
// with content.
func certDir(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	for _, f := range BuildKitCertFiles {
		if err := os.WriteFile(filepath.Join(dir, f), []byte("PEM"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	return dir
}

func TestBuilderProbesOffByDefault(t *testing.T) {
	c, err := LoadWorker(envOf(workerEnv(t)))
	if err != nil {
		t.Fatal(err)
	}
	want := BuilderProbes{Interval: DefaultBuilderProbeInterval}
	if c.BuilderProbes.Servers != nil || c.BuilderProbes.CertDir != "" || c.BuilderProbes.Interval != want.Interval ||
		c.BuilderProbes.On() {
		t.Fatalf("builder probes %+v, want %+v, off", c.BuilderProbes, want)
	}
	if s := c.String(); !strings.Contains(s, " builder_probes=0 builder_probe_interval=1m0s ") {
		t.Fatalf("String() = %q", s)
	}
}

func TestBuilderProbesLoad(t *testing.T) {
	env := workerEnv(t)
	dir := certDir(t)
	env[BuildKitServersVar] = testBuildKitServers
	env[BuildKitCertDirVar] = dir
	env[BuilderProbeIntervalVar] = "30s"
	c, err := LoadWorker(envOf(env))
	if err != nil {
		t.Fatal(err)
	}
	bp := c.BuilderProbes
	wantServers := map[string]string{"linux/amd64": "tcp://bk-amd64:1234", "linux/arm64": "tcp://bk-arm64:1234/"}
	if !maps.Equal(bp.Servers, wantServers) || bp.CertDir != dir || bp.Interval != 30*time.Second || !bp.On() {
		t.Fatalf("builder probes %+v", bp)
	}
	if s := c.String(); !strings.Contains(s, " builder_probes=2 builder_probe_interval=30s ") {
		t.Fatalf("String() = %q", s)
	}
}

func TestBuilderProbesRefusals(t *testing.T) {
	cases := map[string]struct {
		servers string
		dir     func(t *testing.T) string
		set     map[string]string
		want    string
	}{
		"servers without a directory": {servers: testBuildKitServers,
			want: "GORDON_BUILDKIT_SERVERS and GORDON_BUILDKIT_CERT_DIR are set together or not at all"},
		"directory without servers": {dir: certDir,
			want: "GORDON_BUILDKIT_SERVERS and GORDON_BUILDKIT_CERT_DIR are set together or not at all"},
		"zero interval": {set: map[string]string{BuilderProbeIntervalVar: "0s"},
			want: `GORDON_BUILDER_PROBE_INTERVAL="0s": want a positive duration`},
		"not JSON":     {servers: "linux/amd64=tcp://bk:1", dir: certDir, want: "GORDON_BUILDKIT_SERVERS: not a JSON object of platform to tcp://host:port"},
		"JSON null":    {servers: "null", dir: certDir, want: "GORDON_BUILDKIT_SERVERS: not a JSON object of platform to tcp://host:port"},
		"no servers":   {servers: "{}", dir: certDir, want: "GORDON_BUILDKIT_SERVERS: no servers"},
		"bad platform": {servers: `{"windows/amd64":"tcp://bk:1"}`, dir: certDir, want: `GORDON_BUILDKIT_SERVERS: platform "windows/amd64" is neither linux/amd64 nor linux/arm64`},
		"bad addresses": {servers: `{"linux/amd64":"http://bk:1","linux/arm64":"tcp://bk:0"}`, dir: certDir,
			want: "GORDON_BUILDKIT_SERVERS: linux/amd64 address \"http://bk:1\" is not tcp://host:port\n" +
				`GORDON_BUILDKIT_SERVERS: linux/arm64 address "tcp://bk:0" is not tcp://host:port`},
		"directory missing": {servers: testBuildKitServers, dir: func(t *testing.T) string {
			return filepath.Join(t.TempDir(), "absent")
		}, want: "absent does not exist"},
		"directory a file": {servers: testBuildKitServers, dir: regularFile, want: "plain is not a directory"},
		"directory under a file": {servers: testBuildKitServers, dir: func(t *testing.T) string {
			return filepath.Join(regularFile(t), "sub")
		}, want: "GORDON_BUILDKIT_CERT_DIR: stat "},
		"certificate missing": {servers: testBuildKitServers, dir: func(t *testing.T) string {
			dir := certDir(t)
			if err := os.Remove(filepath.Join(dir, "tls.key")); err != nil {
				t.Fatal(err)
			}
			return dir
		}, want: "tls.key does not exist"},
		"certificate empty": {servers: testBuildKitServers, dir: func(t *testing.T) string {
			dir := certDir(t)
			if err := os.WriteFile(filepath.Join(dir, "ca.crt"), nil, 0o600); err != nil {
				t.Fatal(err)
			}
			return dir
		}, want: "ca.crt is empty"},
		"certificate a directory": {servers: testBuildKitServers, dir: func(t *testing.T) string {
			dir := certDir(t)
			if err := os.Remove(filepath.Join(dir, "tls.crt")); err != nil {
				t.Fatal(err)
			}
			if err := os.Mkdir(filepath.Join(dir, "tls.crt"), 0o700); err != nil {
				t.Fatal(err)
			}
			return dir
		}, want: "tls.crt is not a regular file"},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			env := workerEnv(t)
			if tc.servers != "" {
				env[BuildKitServersVar] = tc.servers
			}
			if tc.dir != nil {
				env[BuildKitCertDirVar] = tc.dir(t)
			}
			maps.Copy(env, tc.set)
			if _, err := LoadWorker(envOf(env)); err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("LoadWorker = %v, want %q", err, tc.want)
			}
		})
	}
}

// regularFile returns the path of a regular file named plain.
func regularFile(t *testing.T) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "plain")
	if err := os.WriteFile(path, []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

func TestValidTCPAddress(t *testing.T) {
	cases := map[string]bool{
		"tcp://bk:1234": true, "tcp://bk:1234/": true, "tcp://10.0.0.1:65535": true,
		"tcp://bk": false, "tcp://:1234": false, "tcp://bk:65536": false, "tcp://bk:+12": false,
		"tcp://u@bk:1": false, "tcp://bk:1/x": false, "tcp://bk:1?x=1": false, "tcp://bk:1?": false,
		"tcp://bk:1#x": false, "unix:///run/bk.sock": false, "%": false,
	}
	for addr, want := range cases {
		if got := validTCPAddress(addr); got != want {
			t.Errorf("validTCPAddress(%q) = %v, want %v", addr, got, want)
		}
	}
}
