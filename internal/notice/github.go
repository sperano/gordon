package notice

import (
	"fmt"
	"regexp"
	"sort"
	"strings"

	"github.com/sperano/gordon/internal/run"
)

// Kinds of Gordon's GitHub notices (notice_kind.py).
const (
	ReviewCap      = "review-cap"
	SuggestionsCap = "suggestions-cap"
)

// Gordon Cole's voice on a pull request (announce_github_start.py).
var (
	PRFollowUpStartedLines = []string{
		"A KELOS AGENT HAS STARTED THIS FOLLOW-UP ROUND.",
		"BACK ON THE CASE! ANOTHER ROUND COMING UP!",
		"YOUR NOTES ARE IN. WE'RE ON IT!",
		"ANOTHER ROUND! THIS ONE STILL HAS THE STUFF!",
	}
	ConflictStartedLines = []string{
		"PUT CAUTION IN THE SHOTGUN SEAT!",
		"TWO ROADS CROSSED ON THIS ONE. EASY DOES IT!",
		"WE'VE GOT A COLLISION! STEADY HANDS!",
		"MAIN MOVED ON US. TIME TO CATCH UP!",
	}
)

const (
	// capPhrase and suggestionsCapPhrase identify the cap notices posted
	// before the markers (cap_review_rounds.CAP_MARKER, SUGGESTIONS_CAP_MARKER).
	capPhrase            = "HAS REACHED ITS REVIEW-BOT ROUND LIMIT"
	suggestionsCapPhrase = "HAS REACHED ITS FIX-SUGGESTIONS ROUND LIMIT"
	capConfig            = "followUp.maxRoundsPerPR"
	suggestionsCapConfig = "followUp.fixSuggestions.maxRounds"
)

// ConflictResolvingLine follows a conflict run's opener: it says what
// the run is doing, which the opener's voice only hints at.
const ConflictResolvingLine = "THIS PULL REQUEST HAS MERGE CONFLICTS WITH ITS BASE BRANCH. " +
	"A KELOS AGENT IS WORKING ON RESOLVING THEM."

// conflictRunName is a conflict run's name: an agent pull request's
// <lead>-<workspace>-conflict-<pr>-<base8>-<head8> (grdn-<id>, task-<id> or
// vik-<id>, run.TaskLeadPattern), any other's
// notask-<hash8>-conflict-<pr>-<base8>-<head8>, or an older
// pr-<hash8>-conflict-..., vik-<task>-<workspace>-pr-conflict-... or
// pr-conflict-<hash8>-...
// (announce_github_start.CONFLICT_NAME).
var conflictRunName = regexp.MustCompile(`^(?:pr-conflict-[0-9a-f]{8}|(?:notask|pr)-[0-9a-f]{8}-conflict|` + run.TaskLeadPattern + `-[a-z0-9-]+-(?:pr-)?conflict)-(\d+)-[0-9a-f]{8}-[0-9a-f]{8}(?:-retry\d+)?$`)

// IsKind is notice_kind.is_kind: by the marker when text carries any
// marker, else by the phrase of a notice posted before the markers.
func IsKind(text, kind, phrase string) bool {
	if len(Kinds(text)) > 0 {
		return HasKind(text, kind, "")
	}
	return phrase != "" && strings.Contains(strings.ToUpper(text), phrase)
}

// ReviewCapPosted and SuggestionsCapPosted recognise the cap notices.
func ReviewCapPosted(text string) bool { return IsKind(text, ReviewCap, capPhrase) }
func SuggestionsCapPosted(text string) bool {
	return IsKind(text, SuggestionsCap, suggestionsCapPhrase)
}

// ReviewCapText is cap_review_rounds.cap_comment.
func ReviewCapText(bots []string, maxRounds int, trigger string) string {
	plural := "S"
	if maxRounds == 1 {
		plural = ""
	}
	sorted := append([]string(nil), bots...)
	sort.Strings(sorted)
	names := make([]string, len(sorted))
	for i, b := range sorted {
		names[i] = "`" + b + "`"
	}
	return fmt.Sprintf("THIS PULL REQUEST %s: REVIEWS BY %s HAVE STARTED "+
		"KELOS FOLLOW-UP AGENTS %d TIME%s, THE CONFIGURED MAXIMUM (`%s`). LATER REVIEWS BY THESE BOTS DO "+
		"NOT START AN AGENT HERE. DON'T LET 'EM RATTLE YOU. TO CONTINUE, COMMENT ON THE PULL REQUEST "+
		"WITH A REQUEST STARTING WITH `%s`, FOR EXAMPLE `%s address the latest review findings`.",
		capPhrase, strings.Join(names, ", "), maxRounds, plural, capConfig, trigger, trigger)
}

// SuggestionsCapText is cap_review_rounds.suggestions_cap_comment: the
// cap stops suggestion fixes on this pull request only and leaves the
// task's fix-suggestions flag as the owner set it.
func SuggestionsCapText(maxRounds int, trigger string) string {
	plural := "ES"
	if maxRounds == 1 {
		plural = ""
	}
	return fmt.Sprintf("THIS PULL REQUEST %s: SUGGESTIONS-ONLY REVIEWS "+
		"OF %d PUSH%s HAVE STARTED KELOS FOLLOW-UP AGENTS, THE CONFIGURED MAXIMUM (`%s`). FIX "+
		"SUGGESTIONS STOP HERE: LATER SUGGESTIONS ON THIS PULL REQUEST STAY IN THE REVIEWS FOR YOU, AND "+
		"ONLY BLOCKING FINDINGS START AN AGENT. TO HAVE SUGGESTIONS FIXED, COMMENT ON THE PULL "+
		"REQUEST WITH A REQUEST STARTING WITH `%s`, FOR EXAMPLE "+
		"`%s fix the latest review's suggestions`.",
		suggestionsCapPhrase, maxRounds, plural, suggestionsCapConfig, trigger, trigger)
}

// PRStartInfo is what a pull request's start notice shows.
type PRStartInfo struct {
	Task, Model, Effort string
	// TaskURL is the task's page in Gordon's web app, a private link set
	// only on a private repository.
	TaskURL string
}

// PRStartText is announce_github_start.started_comment, announced at
// submission: no JOB UID and NODE rows (the run ledger, not the comment,
// deduplicates Gordon's runs, and no pod exists yet). A conflict run's
// notice says, after its opener, that the agent is resolving the
// conflicts.
func PRStartText(s PRStartInfo) string {
	lines, intro := PRFollowUpStartedLines, ""
	if conflictRunName.MatchString(s.Task) {
		lines, intro = ConflictStartedLines, ConflictResolvingLine+"\n\n"
	}
	rows := []string{"| | |", "|---|---|"}
	if s.Model != "" {
		rows = append(rows, "| MODEL | `"+s.Model+"` |")
	}
	if s.Effort != "" {
		rows = append(rows, "| EFFORT | `"+s.Effort+"` |")
	}
	rows = append(rows, "| KELOS TASK | `"+s.Task+"` |")
	linkBlock := ""
	if s.TaskURL != "" {
		linkBlock = "[" + taskLinkName + "](" + s.TaskURL + ")\n\n"
	}
	return PickLine(lines, s.Task) + "\n\n" + intro + strings.Join(rows, "\n") + "\n\n" + linkBlock + startCloser
}
