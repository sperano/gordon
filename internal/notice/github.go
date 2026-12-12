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
)

const (
	// capPhrase and suggestionsCapPhrase identify the cap notices posted
	// before the markers (cap_review_rounds.CAP_MARKER, SUGGESTIONS_CAP_MARKER).
	capPhrase            = "HAS REACHED ITS REVIEW-BOT ROUND LIMIT"
	suggestionsCapPhrase = "HAS REACHED ITS FIX-SUGGESTIONS ROUND LIMIT"
	capConfig            = "followUp.maxRoundsPerPR"
	suggestionsCapConfig = "followUp.fixSuggestions.maxRounds"
)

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
