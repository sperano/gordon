package config

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/x509"
	"encoding/pem"
	"strings"
	"testing"

	"github.com/sperano/gordon/internal/webpush"
)

// vapidKey is a fresh P-256 key, its private half as a SEC 1 PEM and its
// public half as a PKIX PEM.
func vapidKey(t *testing.T) (*ecdsa.PrivateKey, string, string) {
	t.Helper()
	k, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	priv, err := x509.MarshalECPrivateKey(k)
	if err != nil {
		t.Fatal(err)
	}
	pub, err := x509.MarshalPKIXPublicKey(&k.PublicKey)
	if err != nil {
		t.Fatal(err)
	}
	return k, string(pem.EncodeToMemory(&pem.Block{Type: "EC PRIVATE KEY", Bytes: priv})),
		string(pem.EncodeToMemory(&pem.Block{Type: "PUBLIC KEY", Bytes: pub}))
}

func TestWorkerWebPushIsOffByDefault(t *testing.T) {
	c, err := LoadWorker(envOf(workerEnv(t)))
	if err != nil {
		t.Fatal(err)
	}
	if c.WebPush.On() || c.WebPush.Subject != "" || !strings.Contains(c.String(), " web_push=false ") {
		t.Fatalf("web push = %+v, String %q; want off", c.WebPush, c.String())
	}
}

func TestWorkerWebPushLoads(t *testing.T) {
	k, priv, _ := vapidKey(t)
	env := workerEnv(t)
	env["GORDON_WEB_PUSH_KEY_FILE"] = file(t, "vapid.pem", priv)
	env["GORDON_WEB_PUSH_SUBJECT"] = "mailto:owner@example.com"
	c, err := LoadWorker(envOf(env))
	if err != nil {
		t.Fatal(err)
	}
	if !c.WebPush.On() || !c.WebPush.Key.Equal(k) || c.WebPush.Subject != "mailto:owner@example.com" {
		t.Fatalf("web push = %+v, want the key and subject", c.WebPush)
	}
	if s := c.String(); !strings.Contains(s, " web_push=true ") || strings.Contains(s, "PRIVATE") {
		t.Fatalf("String() = %q", s)
	}
}

func TestWorkerWebPushRefusals(t *testing.T) {
	_, priv, pub := vapidKey(t)
	cases := map[string]struct {
		key, subject, want string
	}{
		"subject alone": {"", "mailto:o@example.com", "GORDON_WEB_PUSH_SUBJECT needs GORDON_WEB_PUSH_KEY_FILE"},
		"no subject":    {priv, "", "GORDON_WEB_PUSH_SUBJECT: want a mailto: or https: URL with GORDON_WEB_PUSH_KEY_FILE"},
		"http subject":  {priv, "http://o.example", "GORDON_WEB_PUSH_SUBJECT: want a mailto: or https: URL"},
		"public key":    {pub, "mailto:o@example.com", `GORDON_WEB_PUSH_KEY_FILE: VAPID key: PEM block "PUBLIC KEY"`},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			env := workerEnv(t)
			if c.key != "" {
				env["GORDON_WEB_PUSH_KEY_FILE"] = file(t, "vapid.pem", c.key)
			}
			env["GORDON_WEB_PUSH_SUBJECT"] = c.subject
			if _, err := LoadWorker(envOf(env)); err == nil || !strings.Contains(err.Error(), c.want) {
				t.Fatalf("LoadWorker = %v, want %q", err, c.want)
			}
		})
	}
}

// webDB is the web mode's environment with a database: its URL and the
// routing file naming the owner.
func webDB(t *testing.T, more map[string]string) map[string]string {
	t.Helper()
	env := map[string]string{"GORDON_DATABASE_URL_FILE": file(t, "db", "postgres://web@db/g\n"),
		"GORDON_ROUTING_CONFIG_FILE": file(t, "routing", `{"policy": {"vikunja_owner": "alice"}}`)}
	for k, v := range more {
		env[k] = v
	}
	return env
}

func TestLoadWebReadsTheWebPushKey(t *testing.T) {
	k, _, pub := vapidKey(t)
	c, err := LoadWeb(envOf(webDB(t, map[string]string{"GORDON_WEB_PUSH_PUBLIC_KEY_FILE": file(t, "vapid.pub", pub)})))
	if err != nil {
		t.Fatal(err)
	}
	want, err := webpush.ApplicationServerKey(&k.PublicKey)
	if err != nil || c.WebPushKey != want {
		t.Fatalf("WebPushKey = %q, want %q (%v)", c.WebPushKey, want, err)
	}
	if c, err = LoadWeb(envOf(webDB(t, nil))); err != nil || c.WebPushKey != "" {
		t.Fatalf("LoadWeb without the key: WebPushKey %q, %v; want none", c.WebPushKey, err)
	}
}

func TestLoadWebRefusesABadWebPushKey(t *testing.T) {
	_, priv, pub := vapidKey(t)
	_, err := LoadWeb(envOf(map[string]string{"GORDON_WEB_PUSH_PUBLIC_KEY_FILE": file(t, "vapid.pub", pub)}))
	want := "GORDON_WEB_PUSH_PUBLIC_KEY_FILE needs GORDON_DATABASE_URL_FILE: the subscriptions are stored there"
	if err == nil || err.Error() != want {
		t.Fatalf("LoadWeb without a database = %v, want %q", err, want)
	}
	_, err = LoadWeb(envOf(webDB(t, map[string]string{"GORDON_WEB_PUSH_PUBLIC_KEY_FILE": file(t, "vapid.pem", priv)})))
	want = "GORDON_WEB_PUSH_PUBLIC_KEY_FILE: VAPID key: no PUBLIC KEY PEM block"
	if err == nil || err.Error() != want {
		t.Fatalf("LoadWeb with a private key = %v, want %q", err, want)
	}
}
