package webpush

import (
	"encoding/base64"
	"errors"
	"strings"
	"testing"
)

func TestSubscriptionValidate(t *testing.T) {
	padded := base64.URLEncoding.EncodeToString(b64(t, rfcUAPublic))
	ok := []Subscription{
		{Endpoint: "https://fcm.googleapis.com/fcm/send/abc", P256dh: rfcUAPublic, Auth: rfcAuth},
		{Endpoint: "https://web.push.apple.com/QAbc", P256dh: padded, Auth: rfcAuth + "=="},
	}
	for _, s := range ok {
		if err := s.Validate(); err != nil {
			t.Errorf("Validate(%+v) = %v, want nil", s, err)
		}
	}
	notOnCurve := base64.RawURLEncoding.EncodeToString(append([]byte{4}, make([]byte, pointBytes-1)...))
	for name, tc := range map[string]struct {
		sub  Subscription
		want string
	}{
		"http":        {Subscription{"http://push.example/x", rfcUAPublic, rfcAuth}, "the endpoint must be an https URL"},
		"no host":     {Subscription{"https:///x", rfcUAPublic, rfcAuth}, "the endpoint must be an https URL"},
		"userinfo":    {Subscription{"https://u:p@push.example/x", rfcUAPublic, rfcAuth}, "the endpoint must be an https URL"},
		"fragment":    {Subscription{"https://push.example/x#f", rfcUAPublic, rfcAuth}, "the endpoint must be an https URL"},
		"IPv4":        {Subscription{"https://10.0.0.1/x", rfcUAPublic, rfcAuth}, "the endpoint's host must be a name, not an address"},
		"IPv6":        {Subscription{"https://[::1]:443/x", rfcUAPublic, rfcAuth}, "the endpoint's host must be a name, not an address"},
		"too long":    {Subscription{"https://push.example/" + strings.Repeat("a", MaxEndpoint), rfcUAPublic, rfcAuth}, "endpoint longer than 2048 bytes"},
		"bad p256dh":  {Subscription{"https://push.example/x", "!!", rfcAuth}, "p256dh is not a base64url P-256 point"},
		"short point": {Subscription{"https://push.example/x", rfcAuth, rfcAuth}, "p256dh is not a base64url P-256 point"},
		"off curve":   {Subscription{"https://push.example/x", notOnCurve, rfcAuth}, "p256dh is not on P-256"},
		"bad auth":    {Subscription{"https://push.example/x", rfcUAPublic, "AAAA"}, "auth is not a base64url 16-byte secret"},
	} {
		err := tc.sub.Validate()
		if !errors.Is(err, ErrSubscription) || err.Error() != "invalid push subscription: "+tc.want {
			t.Errorf("%s: Validate = %v, want %q", name, err, tc.want)
		}
	}
}
