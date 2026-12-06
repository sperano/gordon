package config

import (
	"log/slog"
	"testing"
	"time"
)

func TestLoadWebDefaults(t *testing.T) {
	c, err := LoadWeb(envOf(nil))
	if err != nil {
		t.Fatalf("LoadWeb: %v", err)
	}
	want := Web{ListenAddr: DefaultListenAddr, AdminAddr: DefaultAdminAddr, LogLevel: slog.LevelInfo,
		ShutdownGrace: DefaultShutdownGrace}
	if c != want {
		t.Fatalf("LoadWeb() = %+v, want %+v", c, want)
	}
}

func TestLoadWebReadsItsSettings(t *testing.T) {
	c, err := LoadWeb(envOf(map[string]string{"GORDON_LISTEN_ADDR": ":8081", "GORDON_ADMIN_ADDR": ":9091",
		"GORDON_LOG_LEVEL": "debug", "GORDON_SHUTDOWN_GRACE": "5s"}))
	if err != nil {
		t.Fatalf("LoadWeb: %v", err)
	}
	want := Web{ListenAddr: ":8081", AdminAddr: ":9091", LogLevel: slog.LevelDebug, ShutdownGrace: 5 * time.Second}
	if c != want {
		t.Fatalf("LoadWeb() = %+v, want %+v", c, want)
	}
}

func TestLoadWebReportsEveryProblem(t *testing.T) {
	_, err := LoadWeb(envOf(map[string]string{"GORDON_LOG_LEVEL": "loud", "GORDON_SHUTDOWN_GRACE": "soon"}))
	want := "GORDON_LOG_LEVEL: log level \"loud\": want debug, info, warn or error\n" +
		"GORDON_SHUTDOWN_GRACE=\"soon\": want a positive duration such as 30s"
	if err == nil || err.Error() != want {
		t.Fatalf("LoadWeb() error = %v, want %q", err, want)
	}
}

func TestLoadWebNeedsNoDatabase(t *testing.T) {
	// The modes with a database refuse to start without one; web has none.
	if _, err := LoadWeb(envOf(map[string]string{"GORDON_DATABASE_URL_FILE": ""})); err != nil {
		t.Fatalf("LoadWeb without a database URL: %v", err)
	}
}
