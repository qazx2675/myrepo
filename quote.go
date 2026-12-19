// quote.go - the only code that adds shell quotes.
package main

import "strings"

// shQuote puts s in single quotes for bash.
func shQuote(s string) string {
	return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'"
}
