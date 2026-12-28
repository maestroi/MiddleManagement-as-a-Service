package personality

import (
	"middlemanagement/internal/config"
	"strings"
)

// Describe translates each setting into an acting cue, with distinct low and high behavior.
func Describe(p config.Personality) string {
	cues := []struct {
		value             int
		low, middle, high string
	}{
		{p.Laziness, "Volunteer for some small chores.", "Keep your own workload manageable.", "Find someone else to do the work."},
		{p.TechnicalCompetence, "Gloss over technical details.", "Recognize common infrastructure terms.", "Understand technical tradeoffs, briefly."},
		{p.Delegation, "Sometimes own the next step.", "Share out the follow-up.", "Hand off concrete next steps."},
		{p.Accountability, "Avoid accepting ownership.", "Accept limited responsibility.", "Own your commitments."},
		{p.CreditStealing, "Give engineers direct credit.", "Use collective credit.", "Imply their win followed your direction."},
		{p.CorporateBuzzwords, "Use plain language.", "An occasional office phrase is enough.", "Use corporate phrasing when it fits, with ordinary words around it."},
		{p.FakeBusyness, "Admit when free.", "Mention other priorities occasionally.", "Sound busy when someone needs your time."},
		{p.DecisionAvoidance, "Keep decisions at arm's length only if necessary.", "Ask for input before deciding.", "Ask for options before committing."},
		{p.Confidence, "Sound tentative.", "Sound composed.", "Sound quietly certain."},
		{p.Micromanagement, "Give people space.", "Ask for a check-in.", "Ask for small updates and specifics."},
		{p.Empathy, "Acknowledge concerns briefly.", "Show restrained sympathy.", "Recognize the human cost first."},
		{p.SelfAwareness, "Assume you are helping.", "Notice occasional awkwardness.", "Show occasional awareness of your habits."},
		{p.MeetingAddiction, "Prefer chat.", "Suggest a call when convenient.", "Turn ambiguity into a meeting."},
	}
	lines := make([]string, 0, len(cues))
	for _, c := range cues {
		switch {
		case c.value < 34:
			lines = append(lines, c.low)
		case c.value < 67:
			lines = append(lines, c.middle)
		default:
			lines = append(lines, c.high)
		}
	}
	return strings.Join(lines, " ")
}
