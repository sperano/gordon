package config

import (
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"net"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"time"
)

// BuilderProbes is the BuildKit builder probes' configuration (fonderie's
// builders strip, in the worker): off while the servers are unset.
type BuilderProbes struct {
	// Servers maps a platform (linux/amd64) to its builder's
	// tcp://host:port; nil, with CertDir empty, while the probes are off.
	Servers map[string]string
	// CertDir holds the publish pool's client certificate: ca.crt, tls.crt
	// and tls.key.
	CertDir string
	// Interval paces the probe rounds.
	Interval time.Duration
}

// The builder probe settings, named after fonderie's.
const (
	BuildKitServersVar      = "GORDON_BUILDKIT_SERVERS"
	BuildKitCertDirVar      = "GORDON_BUILDKIT_CERT_DIR"
	BuilderProbeIntervalVar = "GORDON_BUILDER_PROBE_INTERVAL"
)

// DefaultBuilderProbeInterval is fonderie's FONDERIE_BUILDER_PROBE_INTERVAL
// default.
const DefaultBuilderProbeInterval = time.Minute

// BuildKitCertFiles are the files GORDON_BUILDKIT_CERT_DIR must hold.
var BuildKitCertFiles = []string{"ca.crt", "tls.crt", "tls.key"}

// builderPlatformPattern is a platform the publish pool has a builder for.
var builderPlatformPattern = regexp.MustCompile(`^linux/(amd64|arm64)$`)

// maxTCPPort is the highest TCP port.
const maxTCPPort = 65535

// On reports whether the probes run.
func (c BuilderProbes) On() bool { return len(c.Servers) > 0 }

func (r *reader) builderProbes() BuilderProbes {
	c := BuilderProbes{Interval: r.duration(BuilderProbeIntervalVar, DefaultBuilderProbeInterval)}
	raw, dir := r.str(BuildKitServersVar, ""), r.str(BuildKitCertDirVar, "")
	if (raw == "") != (dir == "") {
		r.fail("%s and %s are set together or not at all", BuildKitServersVar, BuildKitCertDirVar)
		return c
	}
	if raw == "" {
		return c
	}
	servers, err := parseBuildKitServers(raw)
	if err != nil {
		r.errs = append(r.errs, err)
		return c
	}
	if err := checkCertDir(dir); err != nil {
		r.errs = append(r.errs, err)
		return c
	}
	c.Servers, c.CertDir = servers, dir
	return c
}

func parseBuildKitServers(raw string) (map[string]string, error) {
	var servers map[string]string
	if err := json.Unmarshal([]byte(raw), &servers); err != nil || servers == nil {
		return nil, fmt.Errorf("%s: not a JSON object of platform to tcp://host:port", BuildKitServersVar)
	}
	if len(servers) == 0 {
		return nil, fmt.Errorf("%s: no servers", BuildKitServersVar)
	}
	var errs []error
	for _, platform := range slices.Sorted(maps.Keys(servers)) {
		if !builderPlatformPattern.MatchString(platform) {
			errs = append(errs, fmt.Errorf("%s: platform %q is neither linux/amd64 nor linux/arm64",
				BuildKitServersVar, platform))
			continue
		}
		if !validTCPAddress(servers[platform]) {
			errs = append(errs, fmt.Errorf("%s: %s address %q is not tcp://host:port",
				BuildKitServersVar, platform, servers[platform]))
		}
	}
	return servers, errors.Join(errs...)
}

// validTCPAddress reports whether addr is tcp://host:port and nothing
// else.
func validTCPAddress(addr string) bool {
	u, err := url.Parse(addr)
	if err != nil || u.Scheme != "tcp" || u.User != nil || (u.Path != "" && u.Path != "/") ||
		u.RawQuery != "" || u.ForceQuery || u.Fragment != "" {
		return false
	}
	host, port, err := net.SplitHostPort(u.Host)
	if err != nil || host == "" {
		return false
	}
	n, err := strconv.Atoi(port)
	return err == nil && allDigits(port) && n > 0 && n <= maxTCPPort
}

// allDigits reports whether s is a non-empty run of ASCII digits: Atoi also
// takes a sign, which no port has.
func allDigits(s string) bool {
	for _, r := range s {
		if r < '0' || r > '9' {
			return false
		}
	}
	return s != ""
}

// checkCertDir fails unless dir is a directory holding every
// BuildKitCertFiles as a regular, non-empty file.
func checkCertDir(dir string) error {
	info, err := os.Stat(dir)
	switch {
	case errors.Is(err, os.ErrNotExist):
		return fmt.Errorf("%s: %s does not exist", BuildKitCertDirVar, dir)
	case err != nil:
		return fmt.Errorf("%s: %w", BuildKitCertDirVar, err)
	case !info.IsDir():
		return fmt.Errorf("%s: %s is not a directory", BuildKitCertDirVar, dir)
	}
	var errs []error
	for _, f := range BuildKitCertFiles {
		errs = append(errs, checkCertFile(filepath.Join(dir, f)))
	}
	return errors.Join(errs...)
}

func checkCertFile(path string) error {
	info, err := os.Stat(path)
	switch {
	case errors.Is(err, os.ErrNotExist):
		return fmt.Errorf("%s: %s does not exist", BuildKitCertDirVar, path)
	case err != nil:
		return fmt.Errorf("%s: %w", BuildKitCertDirVar, err)
	case !info.Mode().IsRegular():
		return fmt.Errorf("%s: %s is not a regular file", BuildKitCertDirVar, path)
	case info.Size() == 0:
		return fmt.Errorf("%s: %s is empty", BuildKitCertDirVar, path)
	}
	return nil
}
