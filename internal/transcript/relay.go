package transcript

import (
	"fmt"
	"regexp"
)

// relayHeader opens the text of a do or a plan an ask sent for the
// owner wherever a run reads it as its request (its prompt, a message
// delivered into it): the ask's agent (or relayUnnamed) fills it in.
const relayHeader = "Relayed for the owner by %s, not typed by the owner: in an ask, the owner told it to " +
	"send this request, and the text below is the owner's instruction in the ask's words. The owner's own " +
	"words are their ask message, in the transcript of the task the ask was on (this one or a task related " +
	"to it): read it with read_transcript when the text is unclear, and where the two differ, the owner's " +
	"own words win."

// relayUnnamed names an ask whose agent the reader does not know.
const relayUnnamed = "an ask"

// relayOpen and relayClose enclose the relayed text.
const (
	relayOpen  = "<relayed-instruction>"
	relayClose = "</relayed-instruction>"
)

// relayClosing matches what would end the relayed block, or the prompt's
// request block around it, early when the relayed text quotes it.
var relayClosing = regexp.MustCompile(`(?i)</(\s*(?:relayed-instruction|request))`)

// Relayed is text, a do's or a plan's an ask sent for the owner, as a
// run reads it: relayHeader naming agent ("" for relayUnnamed), then the
// text in a relayed-instruction block, a closing tag it quotes escaped.
func Relayed(agent, text string) string {
	who := relayUnnamed
	if agent != "" {
		who = "the ask agent " + agent
	}
	return fmt.Sprintf(relayHeader, who) + "\n\n" + relayOpen + "\n" +
		relayClosing.ReplaceAllString(text, `<\/$1`) + "\n" + relayClose
}
