// Package quickadd parses the quick-add line: one line of text in which a
// word starting with a sigil sets a typed field of the task it creates,
// and the rest is the task's title.
//
//	+project   the project (a configured one)
//	@agent     the agent (a configured variant)
//	*value     a mode (chat, or ask, its stored name; do) or a flag (local, manual-steps,
//	           auto-merge)
//	!effort    the effort (one the task's agent takes)
//	cores:name a configured cores choice
//	mem:name   a configured memory limit choice
//	#relation  a related task by Gordon id: #12 (related), #parent:12,
//	           #blocked:12, #related:12
//
// A token is a sigil at the start of a word followed by a letter or a
// digit, up to the next blank; a sigil anywhere else ("a * b", "C++",
// "me@example.com", "wow!") is text. `\` before a sigil at the start of a
// word keeps the word as text without the backslash, and nothing is a
// token between double quotes, which are dropped when they open on a
// sigil ("@home") and kept otherwise. A token whose value is unknown is
// never text and never dropped: its chip carries the error.
//
// Only this one line is parsed: a description, a comment or a reply
// never is. Every client (the web app, later the terminal and native
// ones) sends its line to the API's parseQuickAdd, so they share the
// syntax.
package quickadd

import (
	"fmt"
	"slices"
	"strconv"
	"strings"
	"unicode/utf8"
)

// MaxLineBytes bounds a quick-add line; MaxTitleBytes its title, as a
// created task's.
const (
	MaxLineBytes  = 2048
	MaxTitleBytes = 250
)

// The sigils and the escape.
const (
	sigilProject  = '+'
	sigilAgent    = '@'
	sigilValue    = '*'
	sigilEffort   = '!'
	sigilRelation = '#'
	escape        = '\\'
	quote         = '"'
)

// Kind is the field a chip sets.
type Kind string

// Chip kinds.
const (
	KindProject  Kind = "project"
	KindAgent    Kind = "agent"
	KindMode     Kind = "mode"
	KindFlag     Kind = "flag"
	KindEffort   Kind = "effort"
	KindCores    Kind = "cores"
	KindMemory   Kind = "memory"
	KindRelation Kind = "relation"
)

// kinds are the kind each sigil's token starts as (a `*` token is a mode
// until its value names a flag).
var kinds = map[rune]Kind{sigilProject: KindProject, sigilAgent: KindAgent, sigilValue: KindMode,
	sigilEffort: KindEffort, sigilRelation: KindRelation}

// Modes a quick-add line may set: ask is the chat mode's stored name.
const (
	ModeAsk = "ask"
	ModeDo  = "do"
)

// ModeChat is the chat mode's token (`*chat`); `*ask`, its stored name,
// stays a token too.
const ModeChat = "chat"

// Modes are the modes a new task may take, in display order.
var Modes = []string{ModeAsk, ModeDo}

// ownerModes are the ops mode and the retired ops modes: an ops task
// needs a target, which only the new task form's typed fields give it,
// so a `*` token naming one is refused, saying where to set it.
var ownerModes = []string{"ops", "aws-apply", "ansible-apply"}

// Flags a quick-add line may set, and the short forms of manual-steps
// and auto-merge and of its opt-out.
const (
	FlagLocal            = "local"
	FlagManualSteps      = "manual-steps"
	flagManualAlias      = "manual"
	FlagAutoMerge        = "auto-merge"
	flagAutoMergeAlias   = "automerge"
	FlagNoAutoMerge      = "no-auto-merge"
	flagNoAutoMergeAlias = "noautomerge"
	relationValueSep     = ":"
	coresField           = "cores choice"
	memoryField          = "memory choice"
)

// Relation kinds, as a relation token and a chip's value name them.
const (
	RelationParent    = "parent"
	RelationBlockedBy = "blocked"
	RelationRelated   = "related"
)

// relationAliases are the names a relation token's kind may take.
var relationAliases = map[string]string{RelationParent: RelationParent, RelationBlockedBy: RelationBlockedBy,
	"blocked-by": RelationBlockedBy, RelationRelated: RelationRelated}

// Project is a project a line may name.
type Project struct {
	Name string
	// Agent is the project's default agent, the one an effort is checked
	// against when the line names no agent; "" when it has none.
	Agent string
	// AskLane reports the project answers ask-mode messages.
	AskLane bool
}

// Catalog is what a line's values are checked against: the trusted
// configuration's projects and agents.
type Catalog struct {
	Projects []Project
	// Agents are the efforts each agent takes, by agent name.
	Agents map[string][]string
	// Cores and Memory are configured choice names.
	Cores  []string
	Memory []string
	// AutoMerge reports an auto-merge label configured: without one, a
	// line cannot turn auto-merge on.
	AutoMerge bool
}

// Chip is a token of the line: the field it sets, or why it sets none.
type Chip struct {
	Kind Kind
	// Start and End bound the token in the line, in UTF-16 code units
	// (a JavaScript string's indices); End is exclusive.
	Start, End int
	// Text is the token as written, sigil included.
	Text string
	// Value is what the token sets, in its canonical spelling: a project
	// or agent name, a mode, a flag, an effort, or "<kind>:<id>" for a
	// relation; "" when Error is set.
	Value string
	// Error is why the token sets nothing; "" for a recognized one.
	Error string
}

// Relation is a relation a line sets: the new task's Kind to Task.
type Relation struct {
	Kind string
	// Task is the other task's Gordon id.
	Task int64
	// Chip is the index of the relation's chip.
	Chip int
}

// Result is a parsed line: only what its tokens set. A field the line
// does not set is empty, and takes the project's default.
type Result struct {
	// Title is the line without its tokens, blanks collapsed.
	Title string
	// Project is the line's project, or the default one given to Parse;
	// "" when neither names a configured project.
	Project     string
	Agent       string
	Mode        string
	Effort      string
	Cores       string
	Memory      string
	Local       bool
	ManualSteps bool
	// AutoMerge is the line's choice: *auto-merge (true) or
	// *no-auto-merge (false); nil for none, which takes the project's
	// auto-merge setting.
	AutoMerge *bool
	Relations []Relation
	Chips     []Chip
	// Problems are why the line cannot be saved besides its chips'
	// errors: no project, no title.
	Problems []string
}

// OK reports a line that can be saved as parsed: no problem and no chip
// in error.
func (r Result) OK() bool {
	return len(r.Problems) == 0 && !slices.ContainsFunc(r.Chips, func(c Chip) bool { return c.Error != "" })
}

// Parse parses line against cat. project is the project of a line that
// names none ("" for none: the line must then name one).
func Parse(line, project string, cat Catalog) Result {
	if len(line) > MaxLineBytes || !utf8.ValidString(line) {
		return Result{Problems: []string{fmt.Sprintf("the line must be valid text of at most %d bytes", MaxLineBytes)}}
	}
	s := scan(line)
	res := Result{Title: strings.Join(s.words, " ")}
	p := &parser{cat: cat, res: &res, autoMergeChip: noChip}
	for _, t := range s.tokens {
		p.token(t)
	}
	p.finish(project)
	return res
}

// parser resolves the scanned tokens into the result's fields and chips.
type parser struct {
	cat Catalog
	res *Result
	// efforts are the chips of the effort tokens, checked once the agent
	// is known.
	efforts []int
	// asks are the chips of the ask mode tokens, checked once the
	// project is known.
	asks []int
	// autoMergeChip is the chip of the auto-merge or no-auto-merge token
	// that set auto-merge, noChip before one did.
	autoMergeChip int
}

// noChip is a chip index no token has.
const noChip = -1

// chip adds t's chip of kind and returns its index.
func (p *parser) chip(t token, kind Kind) int {
	p.res.Chips = append(p.res.Chips, Chip{Kind: kind, Start: t.start, End: t.end, Text: t.text()})
	return len(p.res.Chips) - 1
}

// set gives chip i its value and sets the field named name, or gives
// the chip the error of a field an earlier token set; it reports the
// field set.
func (p *parser) set(i int, field *string, value, name string) bool {
	c := &p.res.Chips[i]
	if *field != "" {
		c.Error = fmt.Sprintf("the %s is already %s", name, shown(name, *field))
		return false
	}
	*field, c.Value = value, value
	return true
}

// shown is a field's value as an error names it: the chat mode by its
// name, not its stored one.
func shown(name, value string) string {
	if name == "mode" && value == ModeAsk {
		return ModeChat
	}
	return value
}

func (p *parser) token(t token) {
	kind := t.kind
	if kind == "" {
		kind = kinds[t.sigil]
	}
	i := p.chip(t, kind)
	if t.kind != "" {
		p.resource(i, t.kind, t.value)
		return
	}
	switch t.sigil {
	case sigilProject:
		p.project(i, t.value)
	case sigilAgent:
		p.agent(i, t.value)
	case sigilValue:
		p.value(i, strings.ToLower(t.value))
	case sigilEffort:
		if p.set(i, &p.res.Effort, strings.ToLower(t.value), "effort") {
			p.efforts = append(p.efforts, i)
		}
	case sigilRelation:
		p.relation(i, strings.ToLower(t.value))
	}
}

// resource resolves a cores:<choice> or mem:<choice> token.
func (p *parser) resource(i int, kind Kind, name string) {
	choices, field := p.cat.Cores, &p.res.Cores
	if kind == KindMemory {
		choices, field = p.cat.Memory, &p.res.Memory
	}
	label := coresField
	if kind == KindMemory {
		label = memoryField
	}
	for _, choice := range choices {
		if strings.EqualFold(choice, name) {
			p.set(i, field, choice, label)
			return
		}
	}
	p.res.Chips[i].Error = fmt.Sprintf("no %s %q", label, name)
}

func (p *parser) project(i int, name string) {
	at := slices.IndexFunc(p.cat.Projects, func(pr Project) bool { return strings.EqualFold(pr.Name, name) })
	if at < 0 {
		p.res.Chips[i].Error = fmt.Sprintf("no project %q", name)
		return
	}
	p.set(i, &p.res.Project, p.cat.Projects[at].Name, "project")
}

func (p *parser) agent(i int, name string) {
	for agent := range p.cat.Agents {
		if strings.EqualFold(agent, name) {
			p.set(i, &p.res.Agent, agent, "agent")
			return
		}
	}
	p.res.Chips[i].Error = fmt.Sprintf("no agent %q", name)
}

// value resolves a `*` token: a mode or a flag.
func (p *parser) value(i int, v string) {
	c := &p.res.Chips[i]
	if v == ModeChat {
		v = ModeAsk
	}
	switch {
	case slices.Contains(Modes, v):
		if p.set(i, &p.res.Mode, v, "mode") && v == ModeAsk {
			p.asks = append(p.asks, i)
		}
	case v == FlagLocal:
		c.Kind, c.Value, p.res.Local = KindFlag, FlagLocal, true
	case v == FlagManualSteps || v == flagManualAlias:
		c.Kind, c.Value, p.res.ManualSteps = KindFlag, FlagManualSteps, true
	case v == FlagAutoMerge || v == flagAutoMergeAlias:
		p.autoMerge(i, true)
	case v == FlagNoAutoMerge || v == flagNoAutoMergeAlias:
		p.autoMerge(i, false)
	case slices.Contains(ownerModes, v):
		c.Error = fmt.Sprintf("mode %s needs an ops target: pick ops and its target in the form", v)
	default:
		c.Error = fmt.Sprintf("no mode or flag %q", v)
	}
}

// autoMerge resolves chip i, an auto-merge (on) or no-auto-merge token:
// a flag, unless an earlier one set auto-merge already or, to turn it
// on, no auto-merge label is configured.
func (p *parser) autoMerge(i int, on bool) {
	c := &p.res.Chips[i]
	c.Kind = KindFlag
	switch {
	case p.autoMergeChip != noChip:
		c.Error = fmt.Sprintf("auto-merge is already set by %s", p.res.Chips[p.autoMergeChip].Text)
		return
	case on && !p.cat.AutoMerge:
		c.Error = "auto-merge is not configured"
		return
	}
	p.autoMergeChip, p.res.AutoMerge = i, &on
	c.Value = FlagNoAutoMerge
	if on {
		c.Value = FlagAutoMerge
	}
}

// relationSyntax is what a relation token must be.
const relationSyntax = "pick a task: #<id>, #parent:<id>, #blocked:<id> or #related:<id>"

func (p *parser) relation(i int, v string) {
	c := &p.res.Chips[i]
	kind, id := RelationRelated, v
	if k, rest, ok := strings.Cut(v, relationValueSep); ok {
		if kind, ok = relationAliases[k]; !ok {
			c.Error = relationSyntax
			return
		}
		id = rest
	}
	task, err := strconv.ParseInt(id, 10, 64)
	if err != nil || task <= 0 || strings.HasPrefix(id, "+") {
		c.Error = relationSyntax
		return
	}
	if slices.ContainsFunc(p.res.Relations, func(r Relation) bool { return r.Task == task }) {
		c.Error = fmt.Sprintf("task #%d is already related", task)
		return
	}
	c.Value = RelationValue(kind, task)
	p.res.Relations = append(p.res.Relations, Relation{Kind: kind, Task: task, Chip: i})
}

// RelationValue is a relation chip's value: "<kind>:<id>".
func RelationValue(kind string, task int64) string {
	return kind + relationValueSep + strconv.FormatInt(task, 10)
}

// finish resolves the project, checks what depends on it (the ask mode,
// the effort) and the title.
func (p *parser) finish(fallback string) {
	res := p.res
	if res.Project == "" {
		if at := slices.IndexFunc(p.cat.Projects, func(pr Project) bool { return pr.Name == fallback }); at >= 0 {
			res.Project = fallback
		}
	}
	var proj Project
	if at := slices.IndexFunc(p.cat.Projects, func(pr Project) bool { return pr.Name == res.Project }); at >= 0 {
		proj = p.cat.Projects[at]
	} else if !slices.ContainsFunc(res.Chips, func(c Chip) bool { return c.Kind == KindProject }) {
		res.Problems = append(res.Problems, "name a project: +project")
	}
	for _, i := range p.asks {
		if proj.Name != "" && !proj.AskLane {
			p.unset(i, &res.Mode, fmt.Sprintf("project %s has no chat lane", proj.Name))
		}
	}
	for _, i := range p.efforts {
		if msg := p.effortError(res.Effort, proj); msg != "" {
			p.unset(i, &res.Effort, msg)
		}
	}
	switch {
	case res.Title == "":
		res.Problems = append(res.Problems, "the title is empty")
	case len(res.Title) > MaxTitleBytes:
		res.Problems = append(res.Problems, fmt.Sprintf("the title is over %d bytes", MaxTitleBytes))
	}
}

// unset turns chip i into an error and clears the field it had set.
func (p *parser) unset(i int, field *string, msg string) {
	c := &p.res.Chips[i]
	c.Value, c.Error, *field = "", msg, ""
}

// effortError is why effort does not suit the task's agent: the line's,
// else proj's default one; with neither, any agent's effort is taken
// (the project is then a problem of its own).
func (p *parser) effortError(effort string, proj Project) string {
	agent := p.res.Agent
	if agent == "" {
		agent = proj.Agent
	}
	if agent == "" {
		for _, efforts := range p.cat.Agents {
			if slices.Contains(efforts, effort) {
				return ""
			}
		}
		return fmt.Sprintf("no effort %q", effort)
	}
	efforts := p.cat.Agents[agent]
	switch {
	case slices.Contains(efforts, effort):
		return ""
	case len(efforts) == 0:
		return fmt.Sprintf("agent %s takes no effort", agent)
	}
	return fmt.Sprintf("agent %s takes %s", agent, strings.Join(efforts, ", "))
}
