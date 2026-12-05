package agent

import (
	"strings"
	"unicode/utf8"
)

// DeriveTitle generates a session title from the first user message.
// It trims the first line and truncates it to at most 100 bytes without
// splitting a multi-byte UTF-8 character.
func DeriveTitle(firstMessage string) string {
	const maxTitleLength = 100
	firstLine := firstMessage
	if newlineIndex := strings.IndexByte(firstMessage, '\n'); newlineIndex >= 0 {
		firstLine = firstMessage[:newlineIndex]
	}
	firstLine = strings.TrimSpace(firstLine)
	if len(firstLine) > maxTitleLength {
		firstLine = firstLine[:maxTitleLength]
		for len(firstLine) > 0 && !utf8.ValidString(firstLine) {
			firstLine = firstLine[:len(firstLine)-1]
		}
	}
	return firstLine
}
