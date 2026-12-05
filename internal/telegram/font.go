package telegram

import (
	"strings"
	"unicode"
	"unicode/utf8"
)

var mathematicalAlphabetRanges = []struct {
	start rune
	base  rune
}{
	{0x1D400, 'A'}, {0x1D41A, 'a'},
	{0x1D434, 'A'}, {0x1D44E, 'a'},
	{0x1D468, 'A'}, {0x1D482, 'a'},
	{0x1D49C, 'A'}, {0x1D4B6, 'a'},
	{0x1D4D0, 'A'}, {0x1D4EA, 'a'},
	{0x1D504, 'A'}, {0x1D51E, 'a'},
	{0x1D538, 'A'}, {0x1D552, 'a'},
	{0x1D56C, 'A'}, {0x1D586, 'a'},
	{0x1D5A0, 'A'}, {0x1D5BA, 'a'},
	{0x1D5D4, 'A'}, {0x1D5EE, 'a'},
	{0x1D608, 'A'}, {0x1D622, 'a'},
	{0x1D63C, 'A'}, {0x1D656, 'a'},
	{0x1D670, 'A'}, {0x1D68A, 'a'},
}

var mathematicalDigitRanges = []rune{
	0x1D7CE, 0x1D7D8, 0x1D7E2, 0x1D7EC, 0x1D7F6,
}

var smallCapitalLetters = map[rune]rune{
	'ᴀ': 'A', 'ʙ': 'B', 'ᴄ': 'C', 'ᴅ': 'D', 'ᴇ': 'E', 'ꜰ': 'F',
	'ɢ': 'G', 'ʜ': 'H', 'ɪ': 'I', 'ᴊ': 'J', 'ᴋ': 'K', 'ʟ': 'L',
	'ᴍ': 'M', 'ɴ': 'N', 'ᴏ': 'O', 'ᴘ': 'P', 'ǫ': 'Q', 'ʀ': 'R',
	'ꜱ': 'S', 'ᴛ': 'T', 'ᴜ': 'U', 'ᴠ': 'V', 'ᴡ': 'W', 'ʏ': 'Y',
	'ᴢ': 'Z',
}

func styledBotText(text string) string {
	var out strings.Builder
	for len(text) > 0 {
		r, size := utf8.DecodeRuneInString(text)
		if unicode.IsSpace(r) {
			out.WriteString(text[:size])
			text = text[size:]
			continue
		}

		end := strings.IndexFunc(text, unicode.IsSpace)
		if end < 0 {
			end = len(text)
		}
		token := text[:end]
		core := strings.TrimLeft(token, "([{<\"'")
		if isUnstyledToken(core) {
			out.WriteString(token)
		} else {
			out.WriteString(styledBotWord(token))
		}
		text = text[end:]
	}
	return out.String()
}

func styledBotWord(word string) string {
	runes := []rune(word)
	for i, r := range runes {
		runes[i] = normalizeStyledRune(r)
	}
	for i, r := range runes {
		if r >= 'a' && r <= 'z' {
			r = 'A' + r - 'a'
		}
		if r >= 'A' && r <= 'Z' {
			runes[i] = 0x1D400 + r - 'A'
			return string(runes[:i]) + string(runes[i]) + smallCaps(string(runes[i+1:]))
		}
	}
	return string(runes)
}

func normalizeStyledRune(r rune) rune {
	if ascii, ok := smallCapitalLetters[r]; ok {
		return unicode.ToLower(ascii)
	}
	for _, block := range mathematicalAlphabetRanges {
		if r >= block.start && r < block.start+26 {
			return block.base + r - block.start
		}
	}
	for _, start := range mathematicalDigitRanges {
		if r >= start && r < start+10 {
			return '0' + r - start
		}
	}
	return r
}

func styledBotAPIFields(value any) any {
	switch typed := value.(type) {
	case map[string]any:
		parseMode, _ := typed["parse_mode"].(string)
		for key, field := range typed {
			switch key {
			case "text", "caption":
				if text, ok := field.(string); ok {
					if strings.EqualFold(parseMode, "HTML") {
						typed[key] = styledHTMLText(text)
					} else {
						typed[key] = styledBotText(text)
					}
				}
			case "html":
				if text, ok := field.(string); ok {
					typed[key] = styledHTMLText(text)
				}
			default:
				typed[key] = styledBotAPIFields(field)
			}
		}
	case map[string]string:
		for key, field := range typed {
			if key == "text" {
				typed[key] = styledBotText(field)
			}
		}
	case []any:
		for i, field := range typed {
			typed[i] = styledBotAPIFields(field)
		}
	case []map[string]any:
		for i, field := range typed {
			typed[i] = styledBotAPIFields(field).(map[string]any)
		}
	case [][]map[string]any:
		for i, row := range typed {
			for j, field := range row {
				typed[i][j] = styledBotAPIFields(field).(map[string]any)
			}
		}
	case [][]map[string]string:
		for i, row := range typed {
			for j, field := range row {
				for key, text := range field {
					if key == "text" {
						typed[i][j][key] = styledBotText(text)
					}
				}
			}
		}
	}
	return value
}

func styledHTMLText(text string) string {
	var out strings.Builder
	for len(text) > 0 {
		switch text[0] {
		case '<':
			end := strings.IndexByte(text, '>')
			if end < 0 {
				out.WriteString(text)
				return out.String()
			}
			out.WriteString(text[:end+1])
			text = text[end+1:]
		case '&':
			end := strings.IndexByte(text, ';')
			if end >= 0 && end <= 16 {
				out.WriteString(text[:end+1])
				text = text[end+1:]
				continue
			}
			out.WriteByte(text[0])
			text = text[1:]
		default:
			end := strings.IndexAny(text, "<&")
			if end < 0 {
				end = len(text)
			}
			out.WriteString(styledBotText(text[:end]))
			text = text[end:]
		}
	}
	return out.String()
}

func isUnstyledToken(token string) bool {
	if strings.HasPrefix(token, "http://") ||
		strings.HasPrefix(token, "https://") ||
		strings.HasPrefix(token, "tg://") ||
		strings.HasPrefix(token, "mailto:") ||
		strings.HasPrefix(token, "/") ||
		strings.HasPrefix(token, "@") {
		return true
	}
	if strings.HasPrefix(token, "-") {
		token = token[1:]
	}
	if token == "" {
		return false
	}
	for _, r := range token {
		if r < '0' || r > '9' {
			return false
		}
	}
	return true
}
