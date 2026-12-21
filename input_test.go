package main

import (
	"reflect"
	"strings"
	"testing"
)

func TestInputEvents(t *testing.T) {
	k := func(kinds ...evKind) (out []Event) {
		for _, x := range kinds {
			out = append(out, Event{Kind: x})
		}
		return
	}
	mouse := func(kind mouseKind, btn, x, y int) []Event {
		return []Event{{Kind: evMouse, Mouse: MouseEvt{Kind: kind, Btn: btn, X: x, Y: y}}}
	}
	for in, want := range map[string][]Event{
		"한q":                                 {{Kind: evRune, R: '한'}, {Kind: evRune, R: 'q'}},
		"\x1bOQ\x1b[12~\x1b[[B":              {{Kind: evFn, N: 2}, {Kind: evFn, N: 2}, {Kind: evFn, N: 2}},
		"\x1b[15~\x1b[[E":                    {{Kind: evFn, N: 5}, {Kind: evFn, N: 5}},
		"\x1b[A\x1b[B\x1bOC\x1b[1;2D":        k(evUp, evDown, evRight, evLeft),
		"\x1b[H\x1b[1~\x1bOF\x1b[4~":         k(evHome, evHome, evEnd, evEnd),
		"\x1b[3~\x1b[3;5~\x1b[5~\x1b[6~":     k(evDelete, evDelete, evPgUp, evPgDn),
		"\t\x1b[Z\r\x7f\x03":                 k(evTab, evBackTab, evEnter, evBackspace, evCtrlC),
		"\x1b\x1b[A":                         k(evEsc, evUp),
		"\x1b[99~\x1b[M !!\xff":              nil,
		"\x1b[12\x03":                        k(evCtrlC),
		"\x1b[<0;5;3M":                       mouse(mousePress, btnLeft, 4, 2),
		"\x1b[<32;6;3M":                      mouse(mouseDrag, btnLeft, 5, 2),
		"\x1b[<36;6;3M":                      mouse(mouseDrag, btnLeft, 5, 2),
		"\x1b[<0;300;3m":                     mouse(mouseRelease, btnLeft, 299, 2),
		"\x1b[<64;1;1M":                      mouse(mouseWheel, btnWheelUp, 0, 0),
		"\x1b[<65;1;1M":                      mouse(mouseWheel, btnWheelDown, 0, 0),
		"\x1b[<35;1;1M\x1b[<0;0;1M":          nil,
		"\x1b[200~ls\r\nq\x1b[31m\x1b[201~x": {{Kind: evPaste, Text: "ls\nq[31m"}, {Kind: evRune, R: 'x'}},
	} {
		var p inputParser
		if got := p.Feed([]byte(in)); !reflect.DeepEqual(got, want) {
			t.Errorf("%q: %+v, want %+v", in, got, want)
		}
		var q inputParser // the same bytes, one at a time
		var got []Event
		for i := range []byte(in) {
			got = append(got, q.Feed([]byte{in[i]})...)
		}
		if !reflect.DeepEqual(got, want) {
			t.Errorf("split %q: %+v, want %+v", in, got, want)
		}
	}
}

func TestInputWait(t *testing.T) {
	var p inputParser
	if p.Feed([]byte("\x1b")) != nil || p.Wait() != escWait {
		t.Fatal("lone ESC must wait")
	}
	if got := p.Flush(); len(got) != 1 || got[0].Kind != evEsc || p.Wait() >= 0 {
		t.Fatalf("%v", got)
	}
	p.Feed([]byte("\x1b[200~abc"))
	if p.Wait() != pasteWait {
		t.Fatal("an open paste must have a limit")
	}
	if got := p.Flush(); len(got) != 1 || got[0].Text != "abc" {
		t.Fatalf("%v", got)
	}
	p.Feed([]byte("\x1b[200~"))
	for i := 0; i < 300; i++ {
		p.Feed([]byte(strings.Repeat("x", 4096)))
	}
	if got := p.Feed([]byte("\x1b[201~q")); len(got) != 2 || len(got[0].Text) > maxPaste || got[1].R != 'q' {
		t.Fatalf("big paste: %d events", len(got))
	}
}
