package kelos_test

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/sperano/gordon/internal/kelos"
)

const (
	secretName  = "gordon-mcp-task-7"
	applyResult = "apply-secret"
)

// sentApply is what one apply request carried.
type sentApply struct{ method, path, query, contentType, body string }

func applyServer(t *testing.T, status int, answer string) (*kelos.Client, *observed, *[]sentApply) {
	t.Helper()
	var sent []sentApply
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		data, _ := io.ReadAll(r.Body) //nolint:errcheck // test server
		sent = append(sent, sentApply{r.Method, r.URL.Path, r.URL.RawQuery, r.Header.Get("Content-Type"), string(data)})
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(status)
		w.Write([]byte(answer)) //nolint:errcheck // test server
	}))
	t.Cleanup(srv.Close)
	o := &observed{}
	return &kelos.Client{BaseURL: srv.URL, Namespace: ns, HTTP: srv.Client(), Observe: o.observe}, o, &sent
}

// TestApplySecretSendsAForcedServerSideApply: one PATCH of the whole
// Opaque Secret, its values in base64, as Gordon's field manager.
func TestApplySecretSendsAForcedServerSideApply(t *testing.T) {
	c, o, sent := applyServer(t, http.StatusOK, `{"kind":"Secret","apiVersion":"v1","data":{"token":"dG9r"}}`)
	if err := c.ApplySecret(context.Background(), secretName, kelos.SecretManager, map[string][]byte{"token": []byte("tok")}); err != nil {
		t.Fatal(err)
	}
	want := sentApply{http.MethodPatch, "/api/v1/namespaces/" + ns + "/secrets/" + secretName,
		"fieldManager=gordon&force=true", "application/apply-patch+yaml",
		`{"apiVersion":"v1","kind":"Secret","metadata":{"name":"` + secretName + `","namespace":"` + ns +
			`"},"type":"Opaque","data":{"token":"dG9r"}}`}
	if len(*sent) != 1 || (*sent)[0] != want {
		t.Fatalf("sent %+v, want %+v", *sent, want)
	}
	if got, want := o.list(), applyResult+"="+kelos.ResultOK; got != want {
		t.Fatalf("observed %q, want %q", got, want)
	}
}

// TestApplySecretOutcomes: a refusal (RBAC, the admission policy) is
// refused, a server failure is not, and each is observed.
func TestApplySecretOutcomes(t *testing.T) {
	for name, c := range map[string]struct {
		status  int
		refused bool
		result  string
	}{
		"forbidden":      {http.StatusForbidden, true, kelos.ResultRefused},
		"invalid":        {http.StatusUnprocessableEntity, true, kelos.ResultRefused},
		"server failure": {http.StatusInternalServerError, false, kelos.ResultError},
	} {
		client, o, _ := applyServer(t, c.status, `{"kind":"Status","reason":"x","message":"no"}`)
		err := client.ApplySecret(context.Background(), secretName, kelos.SecretManager, map[string][]byte{"token": []byte("tok")})
		if err == nil || kelos.IsRefused(err) != c.refused {
			t.Errorf("%s: err %v, refused %v; want refused %v", name, err, kelos.IsRefused(err), c.refused)
		}
		if got, want := o.list(), applyResult+"="+c.result; got != want {
			t.Errorf("%s: observed %q, want %q", name, got, want)
		}
	}
}

// TestApplySecretAppliesAsTheGivenManager: the planning manager's apply
// names it, so its keys are its own and Gordon's apply keeps them.
func TestApplySecretAppliesAsTheGivenManager(t *testing.T) {
	c, _, sent := applyServer(t, http.StatusOK, `{"kind":"Secret","apiVersion":"v1"}`)
	if err := c.ApplySecret(context.Background(), secretName, kelos.PlanSecretManager,
		map[string][]byte{"plan-token": []byte("tok")}); err != nil {
		t.Fatal(err)
	}
	if len(*sent) != 1 || (*sent)[0].query != "fieldManager=gordon-plan&force=true" {
		t.Fatalf("sent %+v, want one apply as gordon-plan", *sent)
	}
}
