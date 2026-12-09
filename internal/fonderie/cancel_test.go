package fonderie

import (
	"errors"
	"net/http"
	"reflect"
	"slices"
	"testing"
)

func TestCancelAnswers(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name, body string
		status     int
		want       CancelResult
	}{
		{"cancelled", `{"id":"b-1","state":"cancelled","cancelledBy":"eric"}`, http.StatusOK,
			CancelResult{Outcome: Cancelled, Build: &Build{ID: "b-1", State: "cancelled", CancelledBy: "eric"}}},
		{"invalid", `{"problems":["X-Fonderie-Actor: at most 100 characters"]}`, http.StatusBadRequest,
			CancelResult{Outcome: Invalid, Problems: []string{"X-Fonderie-Actor: at most 100 characters"}}},
		{"not found", `{"error":"build not found"}`, http.StatusNotFound,
			CancelResult{Outcome: NotFound, Message: "build not found"}},
		{"not cancellable", `{"error":"not cancellable","state":"succeeded"}`, http.StatusConflict,
			CancelResult{Outcome: NotCancellable, Message: "not cancellable", State: "succeeded"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			c, reqs := fakeAnswer(t, tc.status, tc.body)
			got, err := c.Cancel(t.Context(), "b-1", "eric")
			if err != nil {
				t.Fatal(err)
			}
			if !reflect.DeepEqual(got, tc.want) {
				t.Errorf("Cancel = %+v, want %+v", got, tc.want)
			}
			r := <-reqs
			if r.method != http.MethodDelete || r.path != buildsPath+"b-1" || r.auth != "Bearer "+testToken ||
				!slices.Equal(r.actors, []string{"eric"}) {
				t.Errorf("request %+v, want DELETE of b-1 as eric with the token", r)
			}
		})
	}
}

func TestCancelEscapesTheIDAndOmitsAnEmptyActor(t *testing.T) {
	t.Parallel()
	c, reqs := fakeAnswer(t, http.StatusNotFound, `{"error":"build not found"}`)
	if _, err := c.Cancel(t.Context(), "a/../b?c", ""); err != nil {
		t.Fatal(err)
	}
	r := <-reqs
	if want := buildsPath + "a%2F..%2Fb%3Fc"; r.path != want || r.actors != nil {
		t.Errorf("path %q, actors %q; want %q and no actor header", r.path, r.actors, want)
	}
}

func TestCancelFailuresAreUnavailable(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name, body string
		status     int
		want       string
	}{
		{"wrong token", `{"error":"unauthorized"}`, http.StatusUnauthorized, "fonderie unavailable: fonderie: 401 unauthorized"},
		{"server error", `{"error":"internal error"}`, http.StatusInternalServerError,
			"fonderie unavailable: fonderie: 500 internal error"},
		{"bad gateway", `<html>`, http.StatusBadGateway, "fonderie unavailable: fonderie: 502 Bad Gateway"},
		{"undocumented status", `{}`, http.StatusForbidden, "fonderie unavailable: fonderie: 403 Forbidden"},
		{"undecodable build", `not json`, http.StatusOK,
			"fonderie unavailable: fonderie: the cancelled build: invalid character 'o' in literal null (expecting 'u')"},
		{"undecodable refusal", `<html>`, http.StatusConflict,
			"fonderie unavailable: fonderie: a 409 answer: invalid character '<' looking for beginning of value"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			c, _ := fakeAnswer(t, tc.status, tc.body)
			got, err := c.Cancel(t.Context(), "b-1", "eric")
			if !errors.Is(err, ErrUnavailable) || err.Error() != tc.want || got.Outcome != 0 {
				t.Errorf("Cancel = %+v, %v; want %q wrapping ErrUnavailable", got, err, tc.want)
			}
		})
	}
}

func TestCancelUnreachable(t *testing.T) {
	t.Parallel()
	c, _ := fakeAnswer(t, http.StatusOK, `{}`)
	c.HTTP = &http.Client{Transport: failingTransport{}}
	if _, err := c.Cancel(t.Context(), "b-1", "eric"); !errors.Is(err, ErrUnavailable) || !errors.Is(err, errDial) {
		t.Errorf("err = %v, want ErrUnavailable wrapping the dial error", err)
	}
}
