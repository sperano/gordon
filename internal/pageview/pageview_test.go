package pageview

import (
	"errors"
	"strings"
	"testing"
)

func TestCheckTakesEveryRoute(t *testing.T) {
	for _, r := range Routes {
		if err := Check(r); err != nil {
			t.Errorf("Check(%q) = %v, want nil", r, err)
		}
		if len(r) > MaxRouteBytes {
			t.Errorf("route %q is longer than MaxRouteBytes", r)
		}
	}
}

func TestRoutesAreSortedAndDistinct(t *testing.T) {
	if len(Routes) == 0 {
		t.Fatal("no routes")
	}
	for i := 1; i < len(Routes); i++ {
		if Routes[i-1] >= Routes[i] {
			t.Errorf("routes %q, %q out of order or repeated", Routes[i-1], Routes[i])
		}
	}
}

func TestCheckRefusesUnknownRoutes(t *testing.T) {
	for _, r := range []string{"", "/tasks/42", "/tasks/:id/", "/board/gordon", "/", "/tasks/:id?x=1", "/nope"} {
		if err := Check(r); !errors.Is(err, ErrUnknownRoute) {
			t.Errorf("Check(%q) = %v, want ErrUnknownRoute", r, err)
		}
	}
}

func TestCheckRefusesOversizedRoutes(t *testing.T) {
	for _, r := range []string{strings.Repeat("a", MaxRouteBytes+1), "/tasks/:id" + strings.Repeat("/", MaxRouteBytes)} {
		if err := Check(r); !errors.Is(err, ErrRouteTooLong) {
			t.Errorf("Check(%d bytes) = %v, want ErrRouteTooLong", len(r), err)
		}
	}
	if err := Check(strings.Repeat("a", MaxRouteBytes)); !errors.Is(err, ErrUnknownRoute) {
		t.Errorf("Check(MaxRouteBytes bytes) = %v, want ErrUnknownRoute", err)
	}
}
