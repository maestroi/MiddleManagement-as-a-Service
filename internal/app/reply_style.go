package app

import (
	"regexp"
	"strings"
)

var (
	extraReplySpaces       = regexp.MustCompile(`[ \t]{2,}`)
	spaceBeforePunctuation = regexp.MustCompile(`[ \t]+([.,!?])`)
)

// Ordinary model replies may use at most one thumbs-up. Strip decorative
// symbols and their modifiers without removing emoji from employee messages.
func filterReplyEmoji(text string, allowThumb bool) string {
	cleaned := strings.Map(func(r rune) rune {
		if r == '👍' && allowThumb {
			allowThumb = false
			return r
		}
		switch {
		case r >= 0x1F000 && r <= 0x1FAFF, r >= 0x2600 && r <= 0x27BF,
			r >= 0xFE0E && r <= 0xFE0F, r >= 0xE0020 && r <= 0xE007F,
			r == '\u200D', r == '\u20E3':
			return -1
		}
		return r
	}, text)
	if cleaned != text {
		cleaned = extraReplySpaces.ReplaceAllString(cleaned, " ")
		cleaned = spaceBeforePunctuation.ReplaceAllString(cleaned, "${1}")
	}
	return strings.TrimSpace(cleaned)
}
