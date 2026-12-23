// quote.go - the only code that adds shell quotes.
package main

import "strings"

// shQuote puts s in single quotes for bash.
func shQuote(s string) string {
	return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'"
}

// bareSafe are the bytes that bash and csh read as themselves, also at the start of a word.
const bareSafe = "ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopqrstuvwxyz0123456789_./:,=@+-"

// bareWord writes the text of a quoted part with a backslash before each special byte, so that
// bash and csh read the same text without quotes. Bytes of other letters (Korean) stay as they are.
func bareWord(b *strings.Builder, s string) {
	for i := 0; i < len(s); i++ {
		c := s[i]
		if c >= 0x80 || strings.IndexByte(bareSafe, c) >= 0 {
			b.WriteByte(c)
			continue
		}
		b.WriteByte('\\')
		b.WriteByte(c)
	}
}

// bareRemote rewrites a one-line command without any quote characters: each '...' part becomes
// backslash escapes (awk 'NR==6{print $2}' -> awk NR==6\{print\ \$2\}). Some gossh versions cut a quote at
// the start and the end of the command, and a command with no quotes survives that. A "..." part
// with $, ` or \ in it is left to the shell, so ok is false and the caller keeps the command.
func bareRemote(cmd string) (string, bool) {
	if _, err := quoteStates(cmd); err != nil || strings.ContainsAny(cmd, "\n\r`") {
		return cmd, false
	}
	var b strings.Builder
	for i := 0; i < len(cmd); {
		c := cmd[i]
		switch {
		case c == '\\' && i+1 < len(cmd):
			b.WriteString(cmd[i : i+2])
			i += 2
		case c == '\'':
			j := strings.IndexByte(cmd[i+1:], '\'')
			if j < 0 {
				return cmd, false
			}
			bareWord(&b, cmd[i+1:i+1+j])
			i += j + 2
		case c == '"':
			j := strings.IndexByte(cmd[i+1:], '"')
			if j < 0 {
				return cmd, false
			}
			in := cmd[i+1 : i+1+j]
			if strings.ContainsAny(in, "$\\") {
				return cmd, false
			}
			bareWord(&b, in)
			i += j + 2
		case c == '$' && i+1 < len(cmd) && strings.IndexByte("('{", cmd[i+1]) >= 0:
			return cmd, false // $( ) $'' ${ } : leave to the shell
		default:
			b.WriteByte(c)
			i++
		}
	}
	return b.String(), true
}
