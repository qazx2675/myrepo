// recdefault.go - the built-in recommendation catalogue (every HPC and 공통 tool).
// recommend.conf on the server is merged on top of it (rec.go mergeRec), so a new
// binary shows new tasks on servers that already have a recommend.conf.
package main

import _ "embed"

//go:embed recommend.default.conf
var defaultRec string

// builtinRec is the catalogue that LoadRec uses. Tests set it to "" to see only their file.
var builtinRec = defaultRec
