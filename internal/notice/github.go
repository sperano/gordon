package notice

import (
	"fmt"
	"sort"
	"strings"
)

// Kinds of Gordon's GitHub notices (notice_kind.py).
const (
	ReviewCap      = "review-cap"
	SuggestionsCap = "suggestions-cap"
	CICap          = "ci-cap"
)

// The review-bot cap notice's details, naming the fixes that count
// toward the cap besides the bots' reviews: CI fixes, thread fixes, or
// both. Its text then names them.
const (
	ReviewCapWithCI           = "ci"
	ReviewCapWithThreads      = "threads"
	ReviewCapWithCIAndThreads = "ci-threads"
)

// ReviewCapDetail is the review-bot cap notice's detail when CI fixes
// (ci) or thread fixes (threads) count toward the cap: "" for neither.
func ReviewCapDetail(ci, threads bool) string {
	switch {
	case ci && threads:
		return ReviewCapWithCIAndThreads
	case ci:
		return ReviewCapWithCI
	case threads:
		return ReviewCapWithThreads
	}
	return ""
}

const (
	// capPhrase and suggestionsCapPhrase open the cap notices' texts
	// (cap_review_rounds.CAP_MARKER, SUGGESTIONS_CAP_MARKER).
	capPhrase            = "HAS REACHED ITS REVIEW-BOT ROUND LIMIT"
	suggestionsCapPhrase = "HAS REACHED ITS FIX-SUGGESTIONS ROUND LIMIT"
	capConfig            = "followUp.maxRoundsPerPR"
	// threadStarters names the thread fixes among a cap's rounds.
	threadStarters       = "UNRESOLVED REVIEW-BOT THREADS"
	suggestionsCapConfig = "followUp.fixSuggestions.maxRounds"
)

// SuggestionsCapPosted recognises a fix-suggestions cap notice on a
// pull request by its phrase.
func SuggestionsCapPosted(text string) bool {
	return strings.Contains(strings.ToUpper(text), suggestionsCapPhrase)
}

// ReviewCapText is cap_review_rounds.cap_comment; detail (ReviewCapDetail)
// names the CI fixes and the thread fixes among the rounds counted, when
// one ran on the pull request.
func ReviewCapText(bots []string, maxRounds int, trigger, detail string) string {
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
	starters := "REVIEWS BY " + strings.Join(names, ", ")
	switch detail {
	case ReviewCapWithCI:
		starters += " AND FAILED CI CHECKS"
	case ReviewCapWithThreads:
		starters += " AND " + threadStarters
	case ReviewCapWithCIAndThreads:
		starters += ", FAILED CI CHECKS AND " + threadStarters
	}
	return fmt.Sprintf("THIS PULL REQUEST %s: %s HAVE STARTED "+
		"KELOS FOLLOW-UP AGENTS %d TIME%s, THE CONFIGURED MAXIMUM (`%s`). LATER REVIEWS BY THESE BOTS DO "+
		"NOT START AN AGENT HERE. DON'T LET 'EM RATTLE YOU. TO CONTINUE, COMMENT ON THE PULL REQUEST "+
		"WITH A REQUEST STARTING WITH `%s`, FOR EXAMPLE `%s address the latest review findings`.",
		capPhrase, starters, maxRounds, plural, capConfig, trigger, trigger)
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

// ciCapPhrase opens the CI fix's cap notice.
const ciCapPhrase = "HAS REACHED ITS FOLLOW-UP ROUND LIMIT"

// CICapText is the notice of a pull request whose failed CI checks start
// no agent: its review-bot rounds, CI fixes and thread fixes reached
// maxRounds. Its REVIEWS cover the thread fixes, which answer review-bot
// threads.
func CICapText(maxRounds int, trigger string) string {
	plural := "S"
	if maxRounds == 1 {
		plural = ""
	}
	return fmt.Sprintf("THIS PULL REQUEST %s: REVIEWS AND FAILED CI CHECKS HAVE STARTED KELOS "+
		"FOLLOW-UP AGENTS %d TIME%s, THE CONFIGURED MAXIMUM (`%s`). ITS FAILED CI CHECKS DO NOT START AN "+
		"AGENT HERE ANY MORE. TO HAVE THEM FIXED, COMMENT ON THE PULL REQUEST WITH A REQUEST STARTING "+
		"WITH `%s`, FOR EXAMPLE `%s fix the failing CI checks`.",
		ciCapPhrase, maxRounds, plural, capConfig, trigger, trigger)
}
