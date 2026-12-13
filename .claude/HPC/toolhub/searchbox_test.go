package main

import "testing"

func TestSearchBoxRules(t *testing.T) {
	var b searchBox
	korean := false
	k := defaultHotKey
	feed := func(s string) {
		for _, r := range s {
			b.Key(Event{Kind: evRune, R: r}, k, &korean)
		}
	}
	feed("ab")
	if b.String() != "ab" {
		t.Fatalf("English: %q", b.String())
	}
	b.Key(Event{Kind: evFn, N: 2}, k, &korean)
	feed("tj")
	if !korean || b.String() != "ab서" || b.han.Preedit() != '서' {
		t.Fatalf("Korean: %q", b.String())
	}
	b.Key(Event{Kind: evFn, N: 2}, k, &korean) // toggle commits
	if korean || b.han.Preedit() != 0 || b.String() != "ab서" {
		t.Fatalf("toggle commit: %q", b.String())
	}
	b.Key(Event{Kind: evFn, N: 2}, k, &korean)
	feed("gk1") // 하 then 1 commits
	if b.String() != "ab서하1" || b.han.Preedit() != 0 {
		t.Fatalf("digit commits: %q", b.String())
	}
	feed("gk설") // pasted rune commits
	if b.String() != "ab서하1하설" {
		t.Fatalf("paste commits: %q", b.String())
	}
	b.Key(Event{Kind: evBackspace}, k, &korean)
	if b.String() != "ab서하1하" {
		t.Fatalf("rune backspace: %q", b.String())
	}
	if b.Key(Event{Kind: evEnter}, k, &korean) || b.Key(Event{Kind: evEsc}, k, &korean) || b.Key(Event{Kind: evUp}, k, &korean) {
		t.Fatal("Enter, Esc and arrows are for the caller")
	}
	feed("gk")
	b.Commit()
	if b.String() != "ab서하1하하" || b.han.Preedit() != 0 {
		t.Fatalf("Commit keeps text: %q", b.String())
	}
	b.Clear()
	if !b.Empty() || !korean {
		t.Fatal("Clear empties the text, the mode stays")
	}
	if hanLabel(true) != "검색[한]: " || hanLabel(false) != "검색[영]: " {
		t.Fatal("labels")
	}
}
