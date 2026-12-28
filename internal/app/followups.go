package app

import (
	"regexp"
	"strings"
)

var (
	checkInLanguage = regexp.MustCompile(`(?i)\bcheck[\s\p{Pd}]?ins?\b|\bagenda.{0,40}\b(?:vrij|ruimte|plek)\b|\b(?:free|available).{0,30}\bcalendar\b|\b(?:check|checken|controll?eren).{0,30}\b(?:agenda|calendar)\b`)
	replySentences  = regexp.MustCompile(`[^.!?\n]+[.!?]*`)
	questionOpener  = regexp.MustCompile(`(?i)^\s*(?:(?:kun|kan|wil|zou) (?:je|jij|jullie)|(?:can|could|would|will) you)\b`)
)

func allowsFollowUp(command, situation string, validatorThread bool) bool {
	if command != "" {
		return command == "meeting" || command == "scheduled" || command == "1on1" || command == "retro"
	}
	switch situation {
	case "work", "incident", "technical", "decision", "promise", "availability":
		return true
	default:
		return validatorThread
	}
}

func limitFollowUps(text string, allowQuestion, allowCheckIn bool) string {
	needsQuestionFilter := strings.Count(text, "?") > 1 || !allowQuestion
	needsCheckInFilter := !allowCheckIn && checkInLanguage.MatchString(text)
	if !needsQuestionFilter && !needsCheckInFilter {
		return text
	}
	var kept []string
	changed := false
	for _, sentence := range replySentences.FindAllString(text, -1) {
		sentence = strings.TrimSpace(sentence)
		if sentence == "" {
			continue
		}
		if !allowCheckIn && checkInLanguage.MatchString(sentence) {
			changed = true
			continue
		}
		if strings.ContainsRune(sentence, '?') || questionOpener.MatchString(sentence) {
			if !allowQuestion {
				changed = true
				continue
			}
			allowQuestion = false
		}
		kept = append(kept, sentence)
	}
	if !changed {
		return text
	}
	return strings.Join(kept, " ")
}
