package auth

import (
	"errors"
	"net/http"
	"strings"
	"testing"

	"github.com/sperano/gordon/internal/event"
)

const alertToken = "alert-token"

var bearerKeys = Keys{event.SourceAlertmanager: []byte(alertToken), event.SourceGitHub: []byte(githubKey)}

func TestVerifyBearer(t *testing.T) {
	cases := map[string]struct {
		keys Keys
		d    event.Delivery
		want error
	}{
		"its token":              {bearerKeys, delivery(event.SourceAlertmanager, "authorization", "Bearer "+alertToken), nil},
		"no header":              {bearerKeys, delivery(event.SourceAlertmanager, "X-Other", "x"), ErrUnsigned},
		"wrong token":            {bearerKeys, delivery(event.SourceAlertmanager, BearerHeader, "Bearer nope"), ErrBadSignature},
		"token with a suffix":    {bearerKeys, delivery(event.SourceAlertmanager, BearerHeader, "Bearer "+alertToken+"x"), ErrBadSignature},
		"no scheme":              {bearerKeys, delivery(event.SourceAlertmanager, BearerHeader, alertToken), ErrBadSignature},
		"basic scheme":           {bearerKeys, delivery(event.SourceAlertmanager, BearerHeader, "Basic "+alertToken), ErrBadSignature},
		"the body's hmac":        {bearerKeys, delivery(event.SourceAlertmanager, BearerHeader, "Bearer "+Digest([]byte(alertToken), []byte("body"))), ErrBadSignature},
		"no token configured":    {Keys{event.SourceGitHub: []byte(githubKey)}, delivery(event.SourceAlertmanager, BearerHeader, "Bearer "+alertToken), ErrBadSignature},
		"another source's token": {bearerKeys, delivery(event.SourceAlertmanager, BearerHeader, "Bearer "+githubKey), ErrBadSignature},
		"over its cap": {bearerKeys, event.Delivery{Source: event.SourceAlertmanager,
			Body: []byte(strings.Repeat("x", MaxAlertmanagerBodyBytes+1)), Headers: map[string]string{BearerHeader: "Bearer " + alertToken}}, ErrTooLarge},
	}
	for name, c := range cases {
		if err := c.keys.Verify(c.d); !errors.Is(err, c.want) {
			t.Errorf("%s: err %v, want %v", name, err, c.want)
		}
	}
}

func TestSignBearer(t *testing.T) {
	header, value, err := Sign(event.SourceAlertmanager, []byte(alertToken), []byte("body"))
	if err != nil || header != BearerHeader || value != "Bearer "+alertToken {
		t.Errorf("Sign = %q %q %v", header, value, err)
	}
	if _, _, err := Sign(event.SourceAlertmanager, nil, []byte("body")); !errors.Is(err, ErrNoKey) {
		t.Errorf("empty token: %v", err)
	}
	if got, ok := MaxBodyBytes(event.SourceAlertmanager); !ok || got != MaxAlertmanagerBodyBytes {
		t.Errorf("MaxBodyBytes(alertmanager) = %d, %v", got, ok)
	}
}

// TestBearerToken: the token of exactly one Authorization header of the
// Bearer scheme, whatever the scheme's case, trimmed; "" for no header,
// two, another scheme, no token or a bare scheme.
func TestBearerToken(t *testing.T) {
	for name, tc := range map[string]struct {
		values []string
		want   string
	}{
		"bearer":         {[]string{"Bearer tok"}, "tok"},
		"lower case":     {[]string{"bearer tok"}, "tok"},
		"upper case":     {[]string{"BEARER tok"}, "tok"},
		"padded":         {[]string{"Bearer  tok "}, "tok"},
		"no header":      {nil, ""},
		"two headers":    {[]string{"Bearer tok", "Bearer tok"}, ""},
		"basic":          {[]string{"Basic tok"}, ""},
		"bare scheme":    {[]string{"Bearer"}, ""},
		"empty token":    {[]string{"Bearer "}, ""},
		"no scheme":      {[]string{"tok"}, ""},
		"scheme run on":  {[]string{"Bearertok"}, ""},
		"another scheme": {[]string{"Bearerx tok"}, ""},
	} {
		h := http.Header{}
		for _, v := range tc.values {
			h.Add(BearerHeader, v)
		}
		if got := BearerToken(h); got != tc.want {
			t.Errorf("%s: BearerToken(%q) = %q, want %q", name, tc.values, got, tc.want)
		}
	}
}
