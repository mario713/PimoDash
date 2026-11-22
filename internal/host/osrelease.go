package host

import (
	"errors"
	"strings"
)

const escapable = "\"$`\\"

var errUnterminatedQuote = errors.New("quoted value is not terminated by a matching quote at the end of the line")

func unquote(value string) (string, error) {
	if value == "" {
		return "", nil
	}
	switch value[0] {
	case '\'':
		return unquoteSingle(value)
	case '"':
		return unquoteDouble(value)
	}
	return value, nil
}

func unquoteSingle(value string) (string, error) {
	if len(value) < 2 || strings.IndexByte(value[1:], '\'') != len(value)-2 {
		return "", errUnterminatedQuote
	}
	return value[1 : len(value)-1], nil
}

func unquoteDouble(value string) (string, error) {
	var b strings.Builder
	for i := 1; i < len(value); i++ {
		switch value[i] {
		case '\\':
			i++
			if i == len(value) {
				return "", errUnterminatedQuote
			}
			if !strings.ContainsRune(escapable, rune(value[i])) {
				b.WriteByte('\\')
			}
			b.WriteByte(value[i])
		case '"':
			if i != len(value)-1 {
				return "", errUnterminatedQuote
			}
			return b.String(), nil
		default:
			b.WriteByte(value[i])
		}
	}
	return "", errUnterminatedQuote
}
