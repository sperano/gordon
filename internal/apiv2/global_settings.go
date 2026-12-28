package apiv2

import (
	"context"
	"net/http"
	"time"

	"github.com/sperano/gordon/internal/route"
	"github.com/sperano/gordon/internal/settings"
	"github.com/sperano/gordon/internal/store"
)

// PathGlobalSettings is the route of the settings that are no project's,
// a ServeMux pattern: GET reads them, PUT replaces them.
const PathGlobalSettings = Prefix + "settings"

// GlobalSettings is the body of a global settings answer: AutoMerge is
// whether a new task whose creation does not say takes auto merge, in
// every project whose own setting is null; DefaultCores and
// DefaultMemory the cores and memory defaults of every project whose own
// are "", "" leaving the dispatch configuration's to decide, which only
// the web app's settings page edits (a PUT keeps them); an empty
// UpdatedBy is a row never edited. Accounts are the subscription
// accounts' settings by name (route.AccountSettings: an account they do
// not name is on, with no end), never null. DefaultAgent, ChatAgent and
// PlanAgent are the default agents (store.AgentDefaults), "" for none.
type GlobalSettings struct {
	AutoMerge     bool                  `json:"auto_merge"`
	DefaultCores  string                `json:"default_cores"`
	DefaultMemory string                `json:"default_memory"`
	Accounts      route.AccountSettings `json:"accounts"`
	DefaultAgent  string                `json:"default_agent"`
	ChatAgent     string                `json:"chat_agent"`
	PlanAgent     string                `json:"plan_agent"`
	UpdatedAt     time.Time             `json:"updated_at"`
	UpdatedBy     string                `json:"updated_by"`
}

// sessionAgents are a, none for nil.
func sessionAgents(a *store.SessionAgents) store.SessionAgents {
	if a == nil {
		return store.SessionAgents{}
	}
	return *a
}

// agentDefaults are a, none for nil.
func agentDefaults(a *store.AgentDefaults) store.AgentDefaults {
	if a == nil {
		return store.AgentDefaults{}
	}
	return *a
}

// resourceDefaults are d, none for nil.
func resourceDefaults(d *store.ResourceDefaults) store.ResourceDefaults {
	if d == nil {
		return store.ResourceDefaults{}
	}
	return *d
}

// globalSettingsEdit is a PUT body: auto_merge is required; accounts,
// when given, replace the stored accounts' settings (an account left out
// is on, with no end), and are kept when omitted, for clients written
// before them; so are default_agent, chat_agent and plan_agent, which go
// together ("" for none).
type globalSettingsEdit struct {
	AutoMerge    *bool                 `json:"auto_merge"`
	Accounts     route.AccountSettings `json:"accounts"`
	DefaultAgent *string               `json:"default_agent"`
	ChatAgent    *string               `json:"chat_agent"`
	PlanAgent    *string               `json:"plan_agent"`
}

// agents are the edit's default agents, nil (the stored ones kept) when
// it gives none; missing names the one it lacks of a partial set.
func (e globalSettingsEdit) agents() (a *store.AgentDefaults, missing string) {
	switch {
	case e.DefaultAgent == nil && e.ChatAgent == nil && e.PlanAgent == nil:
		return nil, ""
	case e.DefaultAgent == nil:
		return nil, "default_agent"
	case e.ChatAgent == nil:
		return nil, "chat_agent"
	case e.PlanAgent == nil:
		return nil, "plan_agent"
	}
	return &store.AgentDefaults{Implementation: *e.DefaultAgent,
		SessionAgents: store.SessionAgents{Chat: *e.ChatAgent, Plan: *e.PlanAgent}}, ""
}

// globalSettings serves PathGlobalSettings, under the settings routes'
// configuration and bound.
func (a *API) globalSettings(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet && r.Method != http.MethodHead && r.Method != http.MethodPut {
		w.Header().Set("Allow", "GET, HEAD, PUT")
		writeJSON(w, http.StatusMethodNotAllowed, Error{Error: ErrMethodNotAllowed})
		return
	}
	if a.settings == nil {
		writeJSON(w, http.StatusServiceUnavailable, Error{Error: ErrNotConfigured})
		return
	}
	select {
	case a.settingsSlots <- struct{}{}:
		defer func() { <-a.settingsSlots }()
	default:
		writeJSON(w, http.StatusServiceUnavailable, Error{Error: ReasonBusy})
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), settingsTimeout)
	defer cancel()
	if r.Method == http.MethodPut {
		a.putGlobalSettings(ctx, w, r)
		return
	}
	got, err := a.settings.Store.GlobalSettings(ctx)
	writeGlobalSettings(w, got, err)
}

// putGlobalSettings replaces the global settings with r's body once it
// is complete, recording the caller as its editor.
func (a *API) putGlobalSettings(ctx context.Context, w http.ResponseWriter, r *http.Request) {
	var edit globalSettingsEdit
	if status, err := decodeBody(w, r, maxSettingsBody, &edit); err != nil {
		writeJSON(w, status, Error{Error: err.Error()})
		return
	}
	if edit.AutoMerge == nil {
		writeJSON(w, http.StatusBadRequest, Error{Error: "invalid body: auto_merge is required"})
		return
	}
	agents, missing := edit.agents()
	if missing != "" {
		writeJSON(w, http.StatusBadRequest, Error{Error: "invalid body: " + missing + " is required"})
		return
	}
	if err := settings.ValidateAccounts(a.settings.Routing, edit.Accounts); err != nil {
		writeJSON(w, http.StatusBadRequest, Error{Error: err.Error()})
		return
	}
	if agents != nil {
		if err := settings.ValidateAgentDefaults(a.settings.Routing, *agents); err != nil {
			writeJSON(w, http.StatusBadRequest, Error{Error: err.Error()})
			return
		}
	}
	got, err := a.settings.Store.UpdateGlobalSettings(ctx, store.GlobalSettings{AutoMerge: *edit.AutoMerge,
		Accounts: edit.Accounts, Agents: agents, UpdatedBy: Caller(r.Context())})
	writeGlobalSettings(w, got, err)
}

// writeGlobalSettings answers a store read or write: the settings, 503
// when the database failed.
func writeGlobalSettings(w http.ResponseWriter, g store.GlobalSettings, err error) {
	if err != nil {
		writeJSON(w, http.StatusServiceUnavailable, Error{Error: ReasonDatabase})
		return
	}
	d := resourceDefaults(g.Resources)
	accounts := g.Accounts
	if accounts == nil {
		accounts = route.AccountSettings{}
	}
	ag := agentDefaults(g.Agents)
	writeJSON(w, http.StatusOK, GlobalSettings{AutoMerge: g.AutoMerge, DefaultCores: d.Cores, DefaultMemory: d.Memory,
		Accounts: accounts, DefaultAgent: ag.Implementation, ChatAgent: ag.Chat, PlanAgent: ag.Plan,
		UpdatedAt: g.UpdatedAt, UpdatedBy: g.UpdatedBy})
}
