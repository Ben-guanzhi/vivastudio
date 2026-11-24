package main

// sqlsig.go — signature help: what the function at the caret takes, and which
// argument the caret is on.
//
// This is the LSP feature signature help, scaled to what a SQL client needs:
// the function names are the standard SQL set, the parameters are described
// in words rather than types (engines disagree about types but agree about
// what COUNT takes), and the ACTIVE argument is the one the caret is inside —
// a nested call counts as its own help, the way every editor behaves.

import "strings"

// sqlSignature is one function's signature.
type sqlSignature struct {
	// Name is the function's name, upper-cased.
	Name string
	// Params describe the arguments in order ("expr", "start", "length").
	Params []string
	// Varying marks a function that takes any number of arguments (CONCAT,
	// COALESCE): the signature shows "..." after the described ones.
	Varying bool
}

// signatureHelpAt is the answer for a caret position.
type signatureHelpAt struct {
	// Name is the function the caret is inside, upper-cased.
	Name string
	// Params are the function's described parameters.
	Params []string
	// Active is the argument the caret is on, 0-based.
	Active int
	// Varying marks a function that takes more arguments than described.
	Varying bool
}

// sqlFunctions is the signature table: the functions a SQL console actually
// completes, with their arguments described in words. The table is
// engine-neutral on purpose — engines disagree about types, and a signature
// that named types would be wrong somewhere.
var sqlFunctions = map[string]sqlSignature{
	"COUNT":     {Name: "COUNT", Params: []string{"expr"}},
	"SUM":       {Name: "SUM", Params: []string{"expr"}},
	"AVG":       {Name: "AVG", Params: []string{"expr"}},
	"MIN":       {Name: "MIN", Params: []string{"expr"}},
	"MAX":       {Name: "MAX", Params: []string{"expr"}},
	"UPPER":     {Name: "UPPER", Params: []string{"text"}},
	"LOWER":     {Name: "LOWER", Params: []string{"text"}},
	"LENGTH":    {Name: "LENGTH", Params: []string{"text"}},
	"TRIM":      {Name: "TRIM", Params: []string{"text"}},
	"SUBSTRING": {Name: "SUBSTRING", Params: []string{"text", "start", "length"}},
	"CONCAT":    {Name: "CONCAT", Params: []string{"value"}, Varying: true},
	"COALESCE":  {Name: "COALESCE", Params: []string{"value", "fallback"}, Varying: true},
	"NULLIF":    {Name: "NULLIF", Params: []string{"value", "not_wanted"}},
	"ABS":       {Name: "ABS", Params: []string{"number"}},
	"ROUND":     {Name: "ROUND", Params: []string{"number", "digits"}},
}

// signatureAt reads the text before the caret and answers what function the
// caret is inside and which argument it is on.
//
// The scan tracks strings (a comma inside quotes is not a separator) and the
// parenthesis depth (a nested call is its own help, so "LOWER(name)" inside
// COUNT(...) shows LOWER, not COUNT). A "(" directly after an identifier
// makes that identifier the enclosing function; a ")" closes it.
func signatureAt(before string) (signatureHelpAt, bool) {
	runes := []rune(before)
	n := len(runes)

	inString := false
	// The stack of enclosing calls: each entry is the function's name and the
	// number of top-level commas seen since its "(".
	type frame struct {
		name   string
		commas int
	}
	var stack []frame

	i := 0
	for i < n {
		r := runes[i]
		switch {
		case r == '\'':
			// A string literal: skip it whole, with '' as the escaped quote.
			i++
			for i < n {
				if runes[i] == '\'' {
					if i+1 < n && runes[i+1] == '\'' {
						i += 2
						continue
					}
					i++
					break
				}
				i++
			}
		case r == '"':
			// A quoted identifier: skip it whole.
			i++
			for i < n && runes[i] != '"' {
				i++
			}
			i++
		case strings.HasPrefix(strings.ToUpper(string(runes[i:])), "--"):
			for i < n && runes[i] != '\n' {
				i++
			}
		case strings.HasPrefix(strings.ToUpper(string(runes[i:])), "/*"):
			end := strings.Index(string(runes[i:]), "*/")
			if end < 0 {
				i = n
				break
			}
			i += end + 2
		case r == '(':
			name := identifierBefore(strings.ToUpper(before), i-1)
			stack = append(stack, frame{name: name})
			i++
		case r == ')':
			if len(stack) > 0 {
				stack = stack[:len(stack)-1]
			}
			i++
		case r == ',':
			if len(stack) > 0 {
				stack[len(stack)-1].commas++
			}
			i++
		default:
			i++
		}
	}

	if len(stack) == 0 || inString {
		// No enclosing call, or the caret sits inside a string literal: a
		// comma or paren there is DATA, not an argument boundary.
		return signatureHelpAt{}, false
	}
	top := stack[len(stack)-1]
	sig, ok := sqlFunctions[top.name]
	if !ok {
		return signatureHelpAt{}, false
	}
	return signatureHelpAt{
		Name:    sig.Name,
		Params:  sig.Params,
		Active:  top.commas,
		Varying: sig.Varying,
	}, true
}

// signatureText renders the help for the editor's hint line: the signature
// with the ACTIVE argument marked. This is what an LSP signature help popup
// shows — the parameters, the current one emphasized.
func signatureText(h signatureHelpAt) string {
	if h.Name == "" {
		return ""
	}
	var parts []string
	for i, p := range h.Params {
		if i == h.Active {
			parts = append(parts, "【"+p+"】")
		} else {
			parts = append(parts, p)
		}
	}
	if h.Varying {
		if len(h.Params) == 0 || h.Active >= len(h.Params) {
			parts = append(parts, "【…】")
		} else {
			parts = append(parts, "…")
		}
	}
	return h.Name + "(" + strings.Join(parts, ", ") + ")"
}
