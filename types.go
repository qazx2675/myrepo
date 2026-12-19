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
}

// LoopSpec is a template with the values of its fields. History stores it.
type LoopSpec struct {
	Template string            // TemplateDef.ID
	Fields   map[string]string // FieldDef.Key -> value
	Cond     string            // CondDef.ID, "" = no condition
	CondArgs map[string]string // FieldDef.Key -> value
	Remote   string            // "" = the loop runs on this server, else on this host through ssh bash -s
}

// FieldDef is one input field of a template or a condition.
type FieldDef struct {
	Key, Label, Default, Help string // Label and Help are Korean
	Required                  bool
}

// TemplateDef describes one loop template.
type TemplateDef struct {
	ID, Name, Help, Example string // Name, Help and Example are for the screen, in Korean
	Fields                  []FieldDef
	Conds                   []string // CondDef.ID values that apply
}

// CondDef describes one condition.
type CondDef struct {
	ID, Name, Help string
	Fields         []FieldDef
}

// LoopResult is the generated text.
type LoopResult struct {
	Text      string   // complete bash text. For a remote loop it contains the ssh heredoc
	FirstText string   // the same loop with the first value only
	Check     []string // scripts that must pass bash -n: Text, and the inner command for gossh
	Gossh     bool     // Text is a gossh command
	HostFile  string   // host file that Text uses, "" if none
	Warnings  []string // Korean
}

// Entry is one line of the shared history.
type Entry struct {
	Time    string // 2006-01-02 15:04:05
	Name    string
	Desc    string
	Target  string
	Command string
	Loop    *LoopSpec // nil for a plain command
}
