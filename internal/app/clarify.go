package app

import (
	"regexp"
	"strings"
	"unicode"

	"middlemanagement/internal/behavior"
	"middlemanagement/internal/storage"
)

var (
	inboxExcuse   = regexp.MustCompile(`(?i)\b(?:inbox|e[ -]?mails?|mailtjes)\b`)
	meetingExcuse = regexp.MustCompile(`(?i)\b(?:in (?:een |ander )?overleg|in a meeting|between calls)\b`)
)

func clarifyReply(lang, input, quoted string, user int64, history []storage.Memory) string {
	if behavior.StopCheckIns(input) {
		return Local(lang, "Fair. I'll drop it.", "Prima. Dan laten we het hierbij.")
	}
	previous := quoted
	if previous == "" {
		for _, m := range history {
			if m.Kind == "manager" && m.User == user {
				previous = m.Body
				break
			}
		}
	}
	inbox := Local(lang, "My inbox is behind. There's nothing for you to do.", "M'n inbox loopt achter. Er staat niks voor jou open.")
	meeting := Local(lang, "Another meeting. There's nothing for you to do.", "Ander overleg. Er staat niks voor jou open.")
	switch {
	case previous == inbox || previous == meeting:
		return Local(lang, "That's all. We can leave it there.", "Dat was het. Laat maar zitten.")
	case inboxExcuse.MatchString(previous):
		return inbox
	case meetingExcuse.MatchString(previous):
		return meeting
	case checkInLanguage.MatchString(previous):
		return Local(lang, "I was talking about a meeting. Nothing concrete, so forget it.", "Ik had het over een overleg. Er lag niks concreets, dus laat maar.")
	default:
		return briefReply(behavior.Backtrack, lang)
	}
}

func repeatsReply(body string, history []storage.Memory) bool {
	normalized := normalizedReply(body)
	if len(normalized) < 42 {
		return false
	}
	for _, m := range history {
		if m.Kind != "manager" {
			continue
		}
		previous := normalizedReply(m.Body)
		if previous == normalized {
			return true
		}
		// Catch a repeated excuse that only adds or drops a final clause.
		shorter, longer := previous, normalized
		if len(shorter) > len(longer) {
			shorter, longer = longer, shorter
		}
		if len(shorter) >= 42 && strings.HasPrefix(longer, shorter+" ") {
			return true
		}
	}
	return false
}

func normalizedReply(text string) string {
	return strings.Join(strings.FieldsFunc(strings.ToLower(text), func(r rune) bool {
		return !unicode.IsLetter(r) && !unicode.IsDigit(r)
	}), " ")
}
