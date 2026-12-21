// pipe.go - join a command and a filter (was part of loop.go).
package main

import "strings"

// capture makes $(cmd). "$((" would start arithmetic.
func capture(cmd string) string {
	if strings.HasPrefix(cmd, "(") {
		cmd = " " + cmd
	}
	return "$(" + cmd + ")"
}

// trimEnd removes spaces and ";" from the end of a command.
func trimEnd(cmd string) string {
	t := strings.TrimRight(cmd, " \t\n;")
	if strings.HasSuffix(t, `\`) { // find ... {} \;
		return strings.TrimRight(cmd, " \t\n")
	}
	return strings.TrimSpace(t)
}

// term ends a command, so that a shell keyword can follow on the same line.
func term(cmd string) string {
	cmd = trimEnd(cmd)
	if strings.HasSuffix(cmd, "&") {
		return cmd + " "
	}
	return cmd + "; "
}

// group puts { } around a command that has more than one part, so that the next | or && applies to all of it.
func group(cmd string) string {
	cmd = trimEnd(cmd)
	st, err := quoteStates(cmd)
	if err != nil {
		return cmd
	}
	for i := range cmd {
		if st[i] != qPlain {
			continue
		}
		amp := cmd[i] == '&' && (i == 0 || cmd[i-1] != '>' && cmd[i-1] != '<') && (i+1 == len(cmd) || cmd[i+1] != '>')
		if amp || cmd[i] == ';' || cmd[i] == '\n' || strings.HasPrefix(cmd[i:], "||") {
			return "{ " + term(cmd) + "}"
		}
	}
	return cmd
}

// pipeTo joins a command and a filter. noInput stops the command from reading the script of a remote loop.
func pipeTo(cmd, filter string, noInput bool) (string, error) {
	for _, s := range []string{cmd, filter} {
		if _, err := quoteStates(s); err != nil {
			return "", err
		}
	}
	filter = strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(filter), "|"))
	if noInput {
		cmd = "{ " + term(cmd) + "} </dev/null"
	} else if filter != "" {
		cmd = group(cmd)
	} else {
		cmd = trimEnd(cmd)
	}
	if filter != "" {
		cmd += " | " + filter
	}
	return cmd, nil
}
