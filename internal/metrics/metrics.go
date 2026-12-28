package metrics

import (
	"fmt"
	"regexp"
)

var patterns = []struct {
	name    string
	pattern *regexp.Regexp
}{
	{"delegated", regexp.MustCompile(`(?i)(can|could|would) you (take|own|handle|cover|lead|draft|investigate|pick|put|check|organize|send|run|ask)|kun jij|kun je.{0,35}(oppakken|regelen|uitzoeken|opstellen|doorsturen|vragen|doen|checken)|please (take|own|handle|cover|lead|draft|investigate|send)`)},
	{"meeting", regexp.MustCompile(`(?i)(let.s|set up|schedule|organize|arrange|find|book|put|agenda|plan|inplannen).{0,35}(meeting|call|sync|slot|minutes|overleg|afstem|kwartier)|overleg.{0,25}inplannen|vergaderagenda`)},
	{"avoided", regexp.MustCompile(`(?i)before (we|i) (decide|commit)|revisit|tradeoffs|what.{0,15}recommend|put together.{0,15}options|until.{0,15}(settle|align)|opties|later.{0,15}(besluit|besliss)|nog.{0,15}afstem`)},
	{"promised", regexp.MustCompile(`(?i)i.ll (get back|follow up|send|share|circle back|come back|take a look)|ik (kom|zal).{0,24}(terug|opsturen|delen|sturen|nakijken)`)},
	{"credited", regexp.MustCompile(`(?i)(my|i.ve been|i was).{0,20}(approach|push|sponsor|direction|aiming|hoping)|we.ve achieved|our (initiative|approach|focus)|onze (aanpak|focus|richting)|die kant.{0,10}(we|ik) op|ik al.{0,15}(wilde|voorstelde)`)},
	{"carm", regexp.MustCompile(`(?i)\bcarm\b`)},
	{"excuse", regexp.MustCompile(`(?i)tied up|double.booked|got a clash|between calls|i.m in a meeting|bit busy right now|other priorities|zit in (een|iets|overleg)|zit even ergens in|nu even druk|ander overleg|volle agenda`)},
}

func Observe(body string) []string {
	var kinds []string
	for _, p := range patterns {
		if p.pattern.MatchString(body) {
			kinds = append(kinds, p.name)
		}
	}
	return kinds
}
func Dashboard(c map[string]int, lang string) string {
	// Fictional estimates use persisted observations and have ceilings below completion.
	progress := min(19.9, 3.7+float64(c["carm"])/100)
	visibility := min(99, 80+c["credited"])
	if lang == "nl" {
		return fmt.Sprintf("Managementdashboard\n\nGeteld in verstuurde berichten\nTaken gedelegeerd: %d\nOverleggen voorgesteld: %d\nBesluiten uitgesteld: %d\nToezeggingen: %d\nIngelost: %d\nSuccessen geclaimd: %d\nCARM-verwijzingen: %d\n\nFictieve KPI’s\nZelf afgeronde taken: 0\nCARM-voortgang: %.1f%%\nZichtbaarheid bij directie: %d%%\nEigen bijdrage: 0.4%%", c["delegated"], c["meeting"], c["avoided"], c["promised"], c["fulfilled"], c["credited"], c["carm"], progress, visibility)
	}
	return fmt.Sprintf("Management Performance Dashboard\n\nCounted in sent replies\nTasks delegated: %d\nMeetings proposed: %d\nDecisions avoided: %d\nPromises made: %d\nPromises fulfilled: %d\nAchievements claimed: %d\nCARM references: %d\n\nFictional KPIs\nTasks personally completed: 0\nCARM progress: %.1f%%\nLeadership visibility: %d%%\nPersonal contribution: 0.4%%", c["delegated"], c["meeting"], c["avoided"], c["promised"], c["fulfilled"], c["credited"], c["carm"], progress, visibility)
}
