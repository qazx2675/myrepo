// types.go - data types that the parts of cmdpick share.
package main

// Capture is the result of one command run.
// Raw keeps the original bytes. Filters run on Raw, not on Lines.
type Capture struct {
	Target    string   // "" = this server, else a host name
	Command   string   // the command that the operator typed
	Raw       []byte   // original standard output
	Lines     []string // Raw split on '\n', without colour codes and control characters (tabs stay)
	Stderr    string
	ExitCode  int
	Truncated bool // output passed the size limit
	TimedOut  bool
	Pasted    bool // pasted text, not the output of Command (Command is "")
}

// Shape is the form of a selection.
type Shape int

const (
	ShapePart   Shape = iota // part of one line
	ShapeColumn              // column block over lines
	ShapeLines               // full lines
	ShapeAreas               // separate areas
)

// Area is one selected part. Line is 0-based. Start and End are byte offsets in Capture.Lines[Line].
type Area struct{ Line, Start, End int }

// Selection holds areas in order of Line, then Start.
type Selection struct {
	Shape Shape
	Areas []Area
}

// Candidate is one suggested filter. Filter is a shell pipeline without the first command.
type Candidate struct {
	Label  string // Korean, for example "열 전체"
	Filter string // for example: awk '{print $5}'
	Output string // real output of Filter on Capture.Raw
	Exact  bool   // Output equals the selected text
	Fixed  bool   // uses a line number or a character position ("위치 고정")
	// Similar: nothing prints exactly the selection, and this is the closest command ("비슷함")
	Similar bool
}
