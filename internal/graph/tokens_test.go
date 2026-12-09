package graph_test

import (
	"bytes"
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/vektah/gqlparser/v2/ast"

	"github.com/sperano/gordon/internal/apitoken"
	"github.com/sperano/gordon/internal/event"
	"github.com/sperano/gordon/internal/graph"
	"github.com/sperano/gordon/internal/graph/graphtest"
	"github.com/sperano/gordon/internal/store"
)

var (
	browser = graph.Caller{User: "eric", Via: graph.ViaForwardAuth}
	native  = graph.Caller{User: "eric", Via: graph.ViaToken, TokenID: 1}
)

// tokenResolver is the owner eric's resolver on s, tokens on or off.
func tokenResolver(s graph.Store, enabled bool) *graph.Resolver {
	return &graph.Resolver{Store: s, Routing: testRouting(), Owner: "eric", TokensEnabled: enabled}
}

const tokenFields = `id name createdAt expiresAt lastUsedAt revokedAt`

// minted is a mintApiToken answer.
type minted struct {
	MintAPIToken struct {
		Token struct {
			ID        string    `json:"id"`
			Name      string    `json:"name"`
			CreatedAt time.Time `json:"createdAt"`
			ExpiresAt time.Time `json:"expiresAt"`
		} `json:"token"`
		Secret string `json:"secret"`
	} `json:"mintApiToken"`
}

func mintAs(t *testing.T, r *graph.Resolver, c graph.Caller, args string) (minted, answer) {
	t.Helper()
	a := runCaller(t, r, c, `mutation { mintApiToken(`+args+`) { token { `+tokenFields+` } secret } }`)
	var m minted
	if len(a.Errors) == 0 {
		if err := json.Unmarshal(a.Data, &m); err != nil {
			t.Fatal(err)
		}
	}
	return m, a
}

func TestMintShowsTheTokenOnceAndStoresItsDigest(t *testing.T) {
	s := &graphtest.Store{}
	r := tokenResolver(s, true)
	m, a := mintAs(t, r, browser, `name: "  laptop  "`)
	if len(a.Errors) > 0 {
		t.Fatalf("errors %q", a.messages())
	}
	got := m.MintAPIToken
	if !apitoken.WellFormed(got.Secret) || got.Token.Name != "laptop" || got.Token.ID != "1" {
		t.Fatalf("minted %+v", got)
	}
	if life := got.Token.ExpiresAt.Sub(got.Token.CreatedAt); life != apitoken.DefaultLifetime {
		t.Fatalf("lifetime %v, want the default %v", life, apitoken.DefaultLifetime)
	}
	if len(s.Tokens) != 1 || !bytes.Equal(s.Tokens[0].Hash, apitoken.Hash(got.Secret)) || s.Tokens[0].Owner != "eric" {
		t.Fatalf("stored %+v, want the secret's digest for eric", s.Tokens)
	}
	m, a = mintAs(t, r, browser, `name: "phone", expiresInDays: 7`)
	if len(a.Errors) > 0 || m.MintAPIToken.Token.ExpiresAt.Sub(m.MintAPIToken.Token.CreatedAt) != 7*apitoken.Day {
		t.Fatalf("7-day mint = %+v, %q", m, a.messages())
	}
	list := runCaller(t, r, browser, `{ apiTokens { enabled disabledReason defaultExpiryDays maxExpiryDays prefix tokens { id name } } }`)
	wantData(t, list, `{"apiTokens":{"enabled":true,"disabledReason":null,"defaultExpiryDays":90,"maxExpiryDays":365,
		"prefix":"gordon_pat_","tokens":[{"id":"2","name":"phone"},{"id":"1","name":"laptop"}]}}`)
	if strings.Contains(string(list.Data), got.Secret) {
		t.Fatal("the list shows a token")
	}
}

func TestListKeepsALiveTokenPastTheEndedCap(t *testing.T) {
	s := &graphtest.Store{}
	r := tokenResolver(s, true)
	if _, a := mintAs(t, r, browser, `name: "old desk"`); len(a.Errors) > 0 {
		t.Fatalf("errors %q", a.messages())
	}
	for i := range graph.MaxListedEndedTokens + 1 {
		m, a := mintAs(t, r, browser, fmt.Sprintf(`name: "ended %d"`, i))
		if len(a.Errors) > 0 {
			t.Fatalf("errors %q", a.messages())
		}
		if a := runCaller(t, r, browser, `mutation { revokeApiToken(id: "`+m.MintAPIToken.Token.ID+`") { id } }`); len(a.Errors) > 0 {
			t.Fatalf("errors %q", a.messages())
		}
	}
	var got struct {
		APITokens struct {
			Tokens []struct{ Name string } `json:"tokens"`
		} `json:"apiTokens"`
	}
	a := runCaller(t, r, browser, `{ apiTokens { tokens { name } } }`)
	if err := json.Unmarshal(a.Data, &got); err != nil {
		t.Fatal(err)
	}
	list := got.APITokens.Tokens
	if len(list) != 1+graph.MaxListedEndedTokens || list[0].Name != "old desk" || list[1].Name != fmt.Sprintf("ended %d", graph.MaxListedEndedTokens) {
		t.Fatalf("%d tokens, first %+v; want the live one, then the %d newest ended", len(list), list[:min(2, len(list))], graph.MaxListedEndedTokens)
	}
}

func TestMintRefusals(t *testing.T) {
	long := strings.Repeat("é", apitoken.MaxNameBytes/2+1)
	for name, c := range map[string]struct{ args, want string }{
		"empty name":     {`name: "  "`, graph.ErrBadTokenName.Error()},
		"control":        {`name: "a\u0007b"`, graph.ErrBadTokenName.Error()},
		"long name":      {`name: "` + long + `"`, graph.ErrBadTokenName.Error()},
		"zero days":      {`name: "a", expiresInDays: 0`, graph.ErrBadTokenExpiry.Error()},
		"too many days":  {`name: "a", expiresInDays: 366`, graph.ErrBadTokenExpiry.Error()},
		"negative days":  {`name: "a", expiresInDays: -1`, graph.ErrBadTokenExpiry.Error()},
		"name of a live": {`name: "taken"`, graph.ErrTokenNameTaken.Error()},
	} {
		t.Run(name, func(t *testing.T) {
			live := store.APIToken{ID: 1, Owner: "eric", Name: "taken", ExpiresAt: time.Date(2100, 1, 1, 0, 0, 0, 0, time.UTC)}
			s := &graphtest.Store{Tokens: []graphtest.Token{{APIToken: live}}}
			_, a := mintAs(t, tokenResolver(s, true), browser, c.args)
			if !slices.Equal(a.messages(), []string{c.want}) || len(s.Tokens) != 1 {
				t.Fatalf("errors %q, tokens %d; want %q and nothing stored", a.messages(), len(s.Tokens), c.want)
			}
		})
	}
	longest := strings.Repeat("a", apitoken.MaxNameBytes)
	if _, a := mintAs(t, tokenResolver(&graphtest.Store{}, true), browser, `name: "`+longest+`", expiresInDays: 365`); len(a.Errors) > 0 {
		t.Fatalf("a name of %d bytes for 365 days = %q", apitoken.MaxNameBytes, a.messages())
	}
}

func TestMintIsRefusedWhileTokensAreOff(t *testing.T) {
	s := &graphtest.Store{}
	r := tokenResolver(s, false)
	_, a := mintAs(t, r, browser, `name: "laptop"`)
	if !slices.Equal(a.messages(), []string{graph.TokensOffReason}) || len(s.Tokens) != 0 {
		t.Fatalf("errors %q, tokens %d; want the off reason and nothing stored", a.messages(), len(s.Tokens))
	}
	wantData(t, runCaller(t, r, browser, `{ apiTokens { enabled disabledReason tokens { id } } }`),
		`{"apiTokens":{"enabled":false,"disabledReason":"`+graph.TokensOffReason+`","tokens":[]}}`)
}

func TestRevokeMarksTheTokenOnce(t *testing.T) {
	at := time.Date(2026, 12, 7, 15, 0, 0, 0, time.UTC)
	s := &graphtest.Store{Now: at}
	r := tokenResolver(s, true)
	mintAs(t, r, browser, `name: "laptop"`)
	wantData(t, runCaller(t, r, browser, `mutation { revokeApiToken(id: 1) { id revokedAt } }`),
		`{"revokeApiToken":{"id":"1","revokedAt":"2026-12-07T15:00:00Z"}}`)
	s.Now = at.Add(time.Hour)
	wantData(t, runCaller(t, r, browser, `mutation { revokeApiToken(id: 1) { revokedAt } }`),
		`{"revokeApiToken":{"revokedAt":"2026-12-07T15:00:00Z"}}`)
	a := runCaller(t, r, browser, `mutation { revokeApiToken(id: 9) { id } }`)
	if !slices.Equal(a.messages(), []string{graph.ErrNoToken.Error()}) {
		t.Fatalf("unknown id = %q", a.messages())
	}
}

// TestTokenCannotManageTokens: a token caller, or a request no
// authentication ran for, reaches none of the token fields, and the
// store is not touched; a token still reads and sends commands.
func TestTokenCannotManageTokens(t *testing.T) {
	queries := []string{
		`{ apiTokens { tokens { id } } }`,
		`mutation { mintApiToken(name: "successor") { secret } }`,
		`mutation { revokeApiToken(id: 1) { id } }`,
	}
	for _, c := range []graph.Caller{native, {}} {
		for _, q := range queries {
			s := &graphtest.Store{Tokens: []graphtest.Token{{APIToken: store.APIToken{ID: 1, Owner: "eric", Name: "a"}}}}
			a := runCaller(t, tokenResolver(s, true), c, q)
			if !slices.Equal(a.messages(), []string{graph.ErrForwardAuthOnly.Error()}) {
				t.Errorf("%v %s: errors %q, want the refusal", c.Via, q, a.messages())
			}
			if len(s.Tokens) != 1 || s.Tokens[0].RevokedAt != nil || len(s.Reads) != 0 {
				t.Errorf("%v %s: the store was touched: %+v, reads %v", c.Via, q, s.Tokens, s.Reads)
			}
		}
	}
	s := commandStore()
	r := tokenResolver(s, true)
	wantData(t, runCaller(t, r, native, `{ projects }`), `{"projects":["gordon"]}`)
	wantData(t, runCaller(t, r, native, `mutation { cancelTask(id: 1, key: "tui-1") { command } }`),
		`{"cancelTask":{"command":"cancel"}}`)
}

// tokenSeedTypes are the schema's stored-token types: every type that
// holds one, directly or through another, is a token type too.
var tokenSeedTypes = []string{"ApiToken"}

// forwardAuthOnlyOthers are the fields refused to a token besides the
// token management ones: cancelBuild acts on fonderie, the web app's
// alone.
var forwardAuthOnlyOthers = []string{"Mutation.cancelBuild"}

// TestOnlyTokenManagementIsForwardAuthOnly pins the token's scope: the
// fields refused to a token are exactly the token management ones and
// forwardAuthOnlyOthers, and every field naming a token is among them.
func TestOnlyTokenManagementIsForwardAuthOnly(t *testing.T) {
	schema := graph.NewExecutableSchema(graph.NewConfig(&graph.Resolver{})).Schema()
	tokenTypes := typesHolding(t, schema, tokenSeedTypes)
	var marked, reaching, named []string
	for _, typ := range []string{"Query", "Mutation", "Subscription"} {
		def := schema.Types[typ]
		if def == nil {
			continue
		}
		for _, f := range def.Fields {
			name := typ + "." + f.Name
			if f.Directives.ForName("forwardAuthOnly") != nil {
				marked = append(marked, name)
			}
			if fieldUses(f, tokenTypes) {
				reaching = append(reaching, name)
			}
			if strings.Contains(strings.ToLower(f.Name), "token") {
				named = append(named, name)
			}
		}
	}
	want := []string{"Query.apiTokens", "Mutation.mintApiToken", "Mutation.revokeApiToken"}
	if wantMarked := slices.Concat(want, forwardAuthOnlyOthers); !slices.Equal(marked, wantMarked) {
		t.Fatalf("@forwardAuthOnly on %v, want %v", marked, wantMarked)
	}
	if !slices.Equal(reaching, want) || !slices.Equal(named, want) {
		t.Fatalf("fields using the token types %v, token fields %v; want both %v", reaching, named, want)
	}
}

// TestTokenMayDecideAgentSubtasks: the owner's go or no-go on an agent's
// proposals is no token management: a native client may send it, and the
// command it stores carries the token's id, as every other command does.
func TestTokenMayDecideAgentSubtasks(t *testing.T) {
	schema := graph.NewExecutableSchema(graph.NewConfig(&graph.Resolver{})).Schema()
	for _, f := range []string{"approveSubtasks", "rejectSubtasks"} {
		def := schema.Types["Mutation"].Fields.ForName(f)
		if def == nil || def.Directives.ForName("forwardAuthOnly") != nil {
			t.Fatalf("Mutation.%s = %+v: want it in the schema without @forwardAuthOnly", f, def)
		}
	}
	s := subtaskStore()
	r := tokenResolver(s, true)
	a := runCaller(t, r, native, `mutation { a: approveSubtasks(id: 1, key: "go", proposals: [8]) { command }
		r: rejectSubtasks(id: 1, key: "no", proposals: [9]) { command } }`)
	wantData(t, a, `{"a":{"command":"approve-subtasks"},"r":{"command":"reject-subtasks"}}`)
	names := make([]event.CommandName, len(s.Commands))
	for i, c := range s.Commands {
		names[i] = c.Name
	}
	if want := []event.CommandName{event.CommandApproveSubtasks, event.CommandRejectSubtasks}; !slices.Equal(names, want) {
		t.Fatalf("stored %v, want %v", names, want)
	}
	if want := []int64{native.TokenID, native.TokenID}; !slices.Equal(s.CommandTokens, want) {
		t.Fatalf("command tokens %v, want the token's id on both %v", s.CommandTokens, want)
	}
}

// typesHolding is seeds and every type of schema whose fields (or an
// input's, or a field's arguments) hold one of them, transitively.
func typesHolding(t *testing.T, schema *ast.Schema, seeds []string) map[string]bool {
	t.Helper()
	holding := map[string]bool{}
	for _, s := range seeds {
		if schema.Types[s] == nil {
			t.Fatalf("no schema type %s", s)
		}
		holding[s] = true
	}
	for grew := true; grew; {
		grew = false
		for name, def := range schema.Types {
			if holding[name] || strings.HasPrefix(name, "__") {
				continue
			}
			for _, f := range def.Fields {
				if fieldUses(f, holding) {
					holding[name], grew = true, true
					break
				}
			}
			for _, member := range def.Types {
				if holding[member] && !holding[name] {
					holding[name], grew = true, true
				}
			}
		}
	}
	return holding
}

// fieldUses reports whether f's type or one of its arguments' is one of
// types (through lists and non-null).
func fieldUses(f *ast.FieldDefinition, types map[string]bool) bool {
	if types[namedType(f.Type)] {
		return true
	}
	for _, a := range f.Arguments {
		if types[namedType(a.Type)] {
			return true
		}
	}
	return false
}

// namedType is t's named type, under its lists.
func namedType(t *ast.Type) string {
	for t.Elem != nil {
		t = t.Elem
	}
	return t.NamedType
}

func TestCallerOfAContextWithoutOne(t *testing.T) {
	if c := graph.CallerOf(t.Context()); c != (graph.Caller{}) || c.Via != graph.ViaNone {
		t.Fatalf("CallerOf(empty) = %+v", c)
	}
	if c := graph.CallerOf(graph.WithCaller(t.Context(), native)); c != native {
		t.Fatalf("CallerOf = %+v, want %+v", c, native)
	}
}
