package app

import "regexp"

var (
	groupMention = regexp.MustCompile(`(^|[^\pL\pN_])@[\pL\pN_]+`)
	namedHandoff = regexp.MustCompile(`(?i:\b(?:ask|tell|have|let|involve|contact|ping|loop in|hand off to|pass (?:it|this) to|assign (?:it|this|the task) to|laat|vraag|betrek|schakel|benader|zet door naar|overdragen aan|doorschuiven naar|afstemmen met)\s+(?:even\s+)?)[*"'“]*\p{Lu}[\pL\pM'-]+\b|\b\p{Lu}[\pL\pM'-]+[ *]+(?i:can (?:handle|own|take|pick|check|look|lead)|should (?:handle|own|take|pick|check|lead)|will (?:handle|own|take|pick|check|lead)|pikt|pakt|neemt|regelt|kan (?:dit|het|oppakken)|moet (?:dit|het|oppakken)|vragen om|inschakelen)\b`)
	namedRequest = regexp.MustCompile(`(?m)^\s*[*"“]*(\p{Lu}[\pL\pM'-]+)[*"”]*,\s*(?i:kun je|kun jij|kan je|kan jij|could you|can you|would you|wil je|wil jij)\b`)
)

func hasNamedHandoff(text string) bool {
	if groupMention.MatchString(text) || namedHandoff.MatchString(text) {
		return true
	}
	match := namedRequest.FindStringSubmatch(text)
	return len(match) > 0 && match[1] != "Sorry" && match[1] != "Thanks" && match[1] != "Dank" && match[1] != "Prima"
}

// A direct handoff is a reply to the employee's actual group message.
// Scheduled messages have no addressee and can only ask for a volunteer.
func groupHandoff(lang, situation string, direct bool) string {
	if !direct {
		return Local(lang, "Can someone in this group take this on and let me know?", "Kan iemand hier dit oppakken en me even laten weten wie?")
	}
	switch situation {
	case "incident":
		return Local(lang, "Can you take the lead on this and keep me posted?", "Kun jij het oppakken en me op de hoogte houden?")
	case "decision":
		return Local(lang, "Can you put together your recommendation and send it over?", "Kun jij je advies op een rijtje zetten en doorsturen?")
	case "technical":
		return Local(lang, "You're closer to this than I am. Can you take a look?", "Jij zit hier dichter op dan ik. Kun jij het oppakken?")
	default:
		return Local(lang, "Can you take this on and let me know how it goes?", "Kun jij dit oppakken en even laten weten hoe het loopt?")
	}
}
