// SPDX-License-Identifier: MIT
// Copyright the ZShellCheck contributors.
package katas

import (
	"reflect"
	"regexp"
	"strings"

	"github.com/afadesigns/zshellcheck/pkg/ast"
	"github.com/afadesigns/zshellcheck/pkg/token"
)

func init() {
	RegisterKata(ast.IndexExpressionNode, Kata{
		ID:    "ZC1001",
		Title: "Use ${} for array element access",
		Description: "In native Zsh, `$my_array[1]` accesses array element 1 and is valid. " +
			"The braced form `${my_array[1]}` is preferred: it is unambiguous, reads " +
			"clearly inside double quotes, and behaves the same under `KSH_ARRAYS`.",
		Severity: SeverityStyle,
		Check:    checkZC1001,
		Fix:      fixZC1001,
	})
	RegisterKata(ast.InvalidArrayAccessNode, Kata{
		ID:    "ZC1001",
		Title: "Use ${} for array element access",
		Description: "In native Zsh, `$my_array[1]` accesses array element 1 and is valid. " +
			"The braced form `${my_array[1]}` is preferred: it is unambiguous, reads " +
			"clearly inside double quotes, and behaves the same under `KSH_ARRAYS`.",
		Severity: SeverityStyle,
		Check:    checkZC1001,
		Fix:      fixZC1001,
	})
}

// fixZC1001 rewrites `$arr[i]` to `${arr[i]}`. Two edits: insert
// `{` between the `$` and the identifier, then insert `}` after
// the closing `]`. Source positions are derived from the violation
// column (which points at the leading `$`) and a quote/brace-aware
// scan for the matching `]`.
func fixZC1001(node ast.Node, v Violation, source []byte) []FixEdit {
	dollarOff := LineColToByteOffset(source, v.Line, v.Column)
	if dollarOff < 0 || dollarOff >= len(source) || source[dollarOff] != '$' {
		return nil
	}
	// Find the `[` that opens the subscript starting from after `$name`.
	// Walk identifier chars then expect `[`.
	i := dollarOff + 1
	for i < len(source) && isIdentByte(source[i]) {
		i++
	}
	if i >= len(source) || source[i] != '[' {
		return nil
	}
	closeOff := findSubscriptClose(source, i)
	if closeOff < 0 {
		return nil
	}
	// Emit one replacement spanning `$name[subscript]` rather than two
	// separate `{` / `}` insertions. A single span lets the fix engine's
	// overlap check see a conflict with an adjacent edit on the same
	// token — notably ZC1073, which deletes the `$` inside `(( … ))`.
	// Two zero-width inserts straddle that delete without overlapping it,
	// so both used to apply and produced the broken `{name[subscript]}`.
	return []FixEdit{{
		Line:    v.Line,
		Column:  v.Column,
		Length:  closeOff + 1 - dollarOff,
		Replace: "${" + string(source[dollarOff+1:closeOff+1]) + "}",
	}}
}

// findSubscriptClose returns the byte offset of the `]` that closes
// the subscript opened at open. Tracks single / double quotes and
// nested `[` so subscripts containing patterns like `arr[$other[i]]`
// or `arr[(R)pat]` close at the right bracket. Returns -1 when no
// match is found before EOF.
func findSubscriptClose(source []byte, open int) int {
	inSingle := false
	inDouble := false
	depth := 1
	for i := open + 1; i < len(source); i++ {
		c := source[i]
		switch {
		case inSingle:
			if c == '\'' {
				inSingle = false
			}
		case inDouble:
			if c == '\\' && i+1 < len(source) {
				i++
				continue
			}
			if c == '"' {
				inDouble = false
			}
		default:
			switch c {
			case '\'':
				inSingle = true
			case '"':
				inDouble = true
			case '[':
				depth++
			case ']':
				depth--
				if depth == 0 {
					return i
				}
			case '\n':
				return -1
			}
		}
	}
	return -1
}

func checkZC1001(node ast.Node) []Violation {
	violations := []Violation{}

	if indexExp, ok := node.(*ast.IndexExpression); ok {
		if ident, ok := indexExp.Left.(*ast.Identifier); ok {
			if len(ident.Value) > 0 && ident.Value[0] == '$' {
				violations = append(violations, Violation{
					KataID: "ZC1001",
					Message: "Prefer `${...}` for array element access. " +
						"`" + ident.Value + "[...]` is valid Zsh, but the braced form is unambiguous and robust under `KSH_ARRAYS`.",
					Line:   ident.Token.Line,
					Column: ident.Token.Column,
					Level:  SeverityStyle,
				})
			}
		}
	} else if arrayAccess, ok := node.(*ast.InvalidArrayAccess); ok {
		if zc1001IsExistenceTest(arrayAccess.Left) {
			return nil
		}
		violations = append(violations, Violation{
			KataID: "ZC1001",
			Message: "Prefer `${...}` for array element access. " +
				"`$my_array[1]` is valid Zsh, but the braced form is unambiguous and robust under `KSH_ARRAYS`.",
			Line:   arrayAccess.Token.Line,
			Column: arrayAccess.Token.Column,
			Level:  SeverityStyle,
		})
	}

	return violations
}

// zc1001IsExistenceTest reports whether the subscripted name is preceded
// by the `$+` existence sigil, as in `$+commands[ls]` or
// `$+functions[foo]`. Those are the parameter-existence operator (it
// returns 0 or 1 inside `(( … ))`), not array element access, so the
// braced-form advice does not apply. The `+` parses as a `$`-prefix
// expression sitting in the access's `Left` position.
func zc1001IsExistenceTest(left ast.Expression) bool {
	prefix, ok := left.(*ast.PrefixExpression)
	return ok && prefix.Operator == "+"
}

func init() {
	RegisterKata(ast.CommandSubstitutionNode, Kata{
		ID:    "ZC1002",
		Title: "Use $(...) instead of backticks",
		Description: "Backticks are the old-style command substitution. " +
			"$(...) is nesting-safe, easier to read, and generally preferred.",
		Severity: SeverityStyle,
		Check:    checkZC1002,
		Fix:      fixZC1002,
	})
}

// fixZC1002 rewrites “ `cmd` “ -> `$(cmd)`. The violation's Line and
// Column point at the opening backtick. Locate the matching closing
// backtick by scanning forward, respecting backslash escapes, and emit
// a single replacement edit spanning both delimiters. Unterminated
// backtick spans are skipped (the parser rejects them earlier; this is
// defensive).
func fixZC1002(node ast.Node, v Violation, source []byte) []FixEdit {
	cs, ok := node.(*ast.CommandSubstitution)
	if !ok {
		return nil
	}
	start := LineColToByteOffset(source, v.Line, v.Column)
	if start < 0 || start >= len(source) || source[start] != '`' {
		return nil
	}

	// Walk forward to find the matching closing backtick. Double-quoted
	// strings and escaped backticks inside the span are preserved.
	end := -1
	for i := start + 1; i < len(source); i++ {
		switch source[i] {
		case '\\':
			i++ // skip escaped char
		case '`':
			end = i
		}
		if end >= 0 {
			break
		}
	}
	if end < 0 {
		return nil
	}

	inner := string(source[start+1 : end])
	// Defensive: if the inner payload already contains `$(...)` shaped
	// parens we could still round-trip, but our parser produced
	// cs.Command so use its stringified form as a sanity cross-check.
	if cs.Command != nil && cs.Command.String() == "" {
		return nil
	}
	return []FixEdit{{
		Line:    v.Line,
		Column:  v.Column,
		Length:  end - start + 1,
		Replace: "$(" + inner + ")",
	}}
}

func checkZC1002(node ast.Node) []Violation {
	violations := []Violation{}

	if cs, ok := node.(*ast.CommandSubstitution); ok {
		violations = append(violations, Violation{
			KataID: "ZC1002",
			Message: "Use $(...) instead of backticks for command substitution. " +
				"The `$(...)` syntax is more readable and can be nested easily.",
			Line:   cs.Token.Line,
			Column: cs.Token.Column,
			Level:  SeverityStyle,
		})
	}

	return violations
}

func init() {
	RegisterKata(ast.SimpleCommandNode, Kata{
		ID:    "ZC1003",
		Title: "Use `((...))` for arithmetic comparisons instead of `[` or `test`",
		Description: "Bash/Zsh have a dedicated arithmetic context `((...))` " +
			"which is cleaner and faster than `[` or `test` for numeric comparisons.",
		Severity: SeverityStyle,
		Check:    checkZC1003,
		Fix:      fixZC1003,
	})
}

// arithCmpReplacements maps the dash-prefixed test-comparison
// operators to their arithmetic equivalents. Used by fixZC1003 to
// rewrite `[ x -eq y ]` → `(( x == y ))`.
var arithCmpReplacements = map[string]string{
	"-eq": "==",
	"-ne": "!=",
	"-lt": "<",
	"-le": "<=",
	"-gt": ">",
	"-ge": ">=",
}

func checkZC1003(node ast.Node) []Violation {
	violations := []Violation{}

	if cmd, ok := node.(*ast.SimpleCommand); ok {
		name := cmd.Name.String()
		if name == "[" || name == "test" {
			for _, arg := range cmd.Arguments {
				val := arg.String()
				// Trim parens added by AST String() method for expressions
				val = strings.Trim(val, "()")

				if _, found := arithCmpReplacements[val]; found {
					violations = append(violations, Violation{
						KataID:  "ZC1003",
						Message: "Use `((...))` for arithmetic comparisons instead of `[` or `test`.",
						Line:    cmd.Token.Line,
						Column:  cmd.Token.Column,
						Level:   SeverityStyle,
					})
					return violations
				}
			}
		}
	}

	return violations
}

// fixZC1003 rewrites `[ x -eq y ]` to `(( x == y ))`. Only the
// `[` form is auto-fixable: replace the opening `[` with `((`,
// the matching `]` with `))`, and the `-eq`/etc. operator with
// its arithmetic equivalent. The `test` form has no closing
// terminator on the line and the surrounding context (pipelines,
// chains) makes a safe rewrite ambiguous; it stays detection-only.
//
// Bails when the command shape doesn't match: more than one
// comparison operator, no `[` byte at the violation column,
// missing close bracket, or no recognised operator.
func fixZC1003(node ast.Node, v Violation, source []byte) []FixEdit {
	cmd, ok := node.(*ast.SimpleCommand)
	if !ok || cmd.Name == nil {
		return nil
	}
	if cmd.Name.String() != "[" {
		return nil
	}
	var op string
	var opIdx int
	for i, arg := range cmd.Arguments {
		val := strings.Trim(arg.String(), "()")
		if _, found := arithCmpReplacements[val]; found {
			if op != "" {
				return nil // multiple ops — not safe to auto-fix
			}
			op = val
			opIdx = i
		}
	}
	if op == "" {
		return nil
	}
	openOff := LineColToByteOffset(source, v.Line, v.Column)
	if openOff < 0 || openOff >= len(source) || source[openOff] != '[' {
		return nil
	}
	closeOff := findTestCloseBracket(source, openOff)
	if closeOff < 0 {
		return nil
	}
	opTok := cmd.Arguments[opIdx]
	opLine := opTok.TokenLiteralNode().Line
	opCol := opTok.TokenLiteralNode().Column
	return []FixEdit{
		{Line: v.Line, Column: v.Column, Length: 1, Replace: "(("},
		{Line: opLine, Column: opCol, Length: len(op), Replace: arithCmpReplacements[op]},
		offsetToEdit(source, closeOff, 1, "))"),
	}
}

func init() {
	kata := Kata{
		ID:    "ZC1004",
		Title: "Use `return` instead of `exit` in functions",
		Description: "Using `exit` in a function terminates the entire shell, which is often unintended " +
			"in interactive sessions or sourced scripts. Use `return` to exit the function.",
		Severity: SeverityWarning,
		Check:    checkZC1004,
	}
	RegisterKata(ast.FunctionDefinitionNode, kata)
	RegisterKata(ast.FunctionLiteralNode, kata)
}

func checkZC1004(node ast.Node) []Violation {
	var body ast.Statement

	switch n := node.(type) {
	case *ast.FunctionDefinition:
		body = n.Body
	case *ast.FunctionLiteral:
		body = n.Body
	default:
		return nil
	}

	violations := []Violation{}

	ast.Walk(body, func(n ast.Node) bool {
		// Stop traversal at subshell boundaries where exit is safe/scoped
		switch t := n.(type) {
		case *ast.GroupedExpression: // ( ... )
			return false
		case *ast.Subshell: // ( ... ) as subshell
			return false
		case *ast.CommandSubstitution: // ` ... `
			return false
		case *ast.DollarParenExpression: // $( ... )
			return false
		case *ast.BlockStatement:
			if t.Token.Type == token.LPAREN { // ( ... ) as a statement block
				return false
			}
		}

		// Match both SimpleCommand (`exit 1`) and bare Identifier
		// wrapped in an ExpressionStatement (`exit` with no args —
		// the parser folds zero-arg command invocations into a plain
		// identifier expression rather than a SimpleCommand).
		switch sn := n.(type) {
		case *ast.SimpleCommand:
			if sn.Name != nil && sn.Name.String() == "exit" {
				violations = append(violations, Violation{
					KataID:  "ZC1004",
					Message: "Use `return` instead of `exit` in functions to avoid killing the shell.",
					Line:    sn.Token.Line,
					Column:  sn.Token.Column,
					Level:   SeverityWarning,
				})
			}
			// Don't descend — the Name Identifier would otherwise
			// double-count as a bare-`exit` hit below.
			return false
		case *ast.Identifier:
			if sn.Value == "exit" {
				violations = append(violations, Violation{
					KataID:  "ZC1004",
					Message: "Use `return` instead of `exit` in functions to avoid killing the shell.",
					Line:    sn.Token.Line,
					Column:  sn.Token.Column,
					Level:   SeverityWarning,
				})
			}
		}
		return true
	})

	return violations
}

func init() {
	RegisterKata(ast.SimpleCommandNode, Kata{
		ID:    "ZC1005",
		Title: "Use whence instead of which",
		Description: "The `which` command is an external command and may not be available on all systems. " +
			"The `whence` command is a built-in Zsh command that provides a more reliable and consistent " +
			"way to find the location of a command.",
		Severity: SeverityInfo,
		Check:    checkZC1005,
		Fix:      fixZC1005,
	})
}

// fixZC1005 rewrites `which` -> `whence` at the command name position.
// Arguments are unchanged; the two builtins share the identifier-query
// shape for the common case.
func fixZC1005(node ast.Node, v Violation, source []byte) []FixEdit {
	cmd, ok := node.(*ast.SimpleCommand)
	if !ok {
		return nil
	}
	ident, ok := cmd.Name.(*ast.Identifier)
	if !ok || ident.Value != "which" {
		return nil
	}
	return []FixEdit{{
		Line:    v.Line,
		Column:  v.Column,
		Length:  len("which"),
		Replace: "whence",
	}}
}

func checkZC1005(node ast.Node) []Violation {
	violations := []Violation{}

	if cmd, ok := node.(*ast.SimpleCommand); ok {
		if ident, ok := cmd.Name.(*ast.Identifier); ok {
			if ident.Value == "which" {
				violations = append(violations, Violation{
					KataID: "ZC1005",
					Message: "Use whence instead of which. The `whence` command is a built-in Zsh command " +
						"that provides a more reliable and consistent way to find the location of a command.",
					Line:   ident.Token.Line,
					Column: ident.Token.Column,
					Level:  SeverityInfo,
				})
			}
		}
	}

	return violations
}

func init() {
	RegisterKata(ast.SimpleCommandNode, Kata{
		ID:    "ZC1006",
		Title: "Prefer [[ over test for tests",
		Description: "The `test` command is an external command and may not be available on all systems. " +
			"The `[[...]]` construct is a Zsh keyword, offering safer and more powerful conditional " +
			"expressions than the traditional `test` command. It prevents word splitting and pathname " +
			"expansion, and supports advanced features like regex matching.",
		Severity: SeverityStyle,
		Check:    checkZC1006,
		// All three of ZC1006 / ZC1020 / ZC1036 fire on the same `test`
		// shape and want the same `[[ … ]]` rewrite that ZC1293 ships.
		// The conflict resolver dedupes overlapping edits.
		Fix: fixZC1293,
	})
}

func checkZC1006(node ast.Node) []Violation {
	violations := []Violation{}

	if cmd, ok := node.(*ast.SimpleCommand); ok {
		if ident, ok := cmd.Name.(*ast.Identifier); ok {
			if ident.Value == "test" {
				violations = append(violations, Violation{
					KataID: "ZC1006",
					Message: "Prefer [[ over test for tests. " +
						"[[ is a Zsh keyword that offers safer and more powerful conditional expressions.",
					Line:   ident.Token.Line,
					Column: ident.Token.Column,
					Level:  SeverityStyle,
				})
			}
		}
	}

	return violations
}

func init() {
	RegisterKata(ast.SimpleCommandNode, Kata{
		ID:    "ZC1007",
		Title: "Avoid using `chmod 777`",
		Description: "Using `chmod 777` is a security risk as it gives read, write, and execute " +
			"permissions to everyone. It's better to use more restrictive permissions.",
		Severity: SeverityWarning,
		Check:    checkZC1007,
	})
}

func checkZC1007(node ast.Node) []Violation {
	violations := []Violation{}

	if cmd, ok := node.(*ast.SimpleCommand); ok {
		if ident, ok := cmd.Name.(*ast.Identifier); ok {
			if ident.Value == "chmod" {
				for _, arg := range cmd.Arguments {
					switch v := arg.(type) {
					case *ast.Identifier:
						if v.Value == "777" {
							violations = append(violations, Violation{
								KataID:  "ZC1007",
								Message: "Avoid using `chmod 777`. It is a security risk.",
								Line:    ident.Token.Line,
								Column:  ident.Token.Column,
								Level:   SeverityWarning,
							})
						}
					case *ast.IntegerLiteral:
						if v.Token.Literal == "777" {
							violations = append(violations, Violation{
								KataID:  "ZC1007",
								Message: "Avoid using `chmod 777`. It is a security risk.",
								Line:    ident.Token.Line,
								Column:  ident.Token.Column,
								Level:   SeverityWarning,
							})
						}
					}
				}
			}
		}
	}

	return violations
}

func init() {
	RegisterKata(ast.LetStatementNode, Kata{
		ID:    "ZC1008",
		Title: "Use `\\$(())` for arithmetic operations",
		Description: "The `let` command is a shell builtin, but the `\\$(())` syntax is more portable " +
			"and generally preferred for arithmetic operations in Zsh. It's also more powerful as it " +
			"can be used in more contexts.",
		Severity: SeverityStyle,
		Check:    checkZC1008,
		// Reuse ZC1013's `let NAME=EXPR` → `(( NAME = EXPR ))` rewrite.
		// All three of ZC1008, ZC1013, ZC1022 fire on the same `let`
		// shape and want the same arithmetic-command form; the
		// conflict resolver dedupes overlapping edits.
		Fix: fixZC1013,
	})
}

func checkZC1008(node ast.Node) []Violation {
	// Duplicate check for 'let' covered by ZC1013?
	// ZC1008 title says \$(()) which is expansion.
	// But check was for LetStatement.
	// Let's keep it as 'let' check for now to match original intent, maybe redundant.
	stmt, ok := node.(*ast.LetStatement)
	if !ok {
		return nil
	}

	return []Violation{{
		KataID:  "ZC1008",
		Message: "Use `\\$(())` for arithmetic operations instead of `let`.",
		Line:    stmt.TokenLiteralNode().Line,
		Column:  stmt.TokenLiteralNode().Column,
		Level:   SeverityStyle,
	}}
}

func init() {
	RegisterKata(ast.SimpleCommandNode, Kata{
		ID:    "ZC1009",
		Title: "Use `((...))` for C-style arithmetic",
		Description: "The `((...))` construct in Zsh allows for C-style arithmetic. " +
			"It is generally more efficient and readable than using `expr` or other " +
			"external commands for arithmetic.",
		Severity: SeverityStyle,
		Check:    checkZC1009,
	})
}

func checkZC1009(node ast.Node) []Violation {
	violations := []Violation{}

	if cmd, ok := node.(*ast.SimpleCommand); ok {
		if ident, ok := cmd.Name.(*ast.Identifier); ok {
			if ident.Value == "expr" {
				violations = append(violations, Violation{
					KataID:  "ZC1009",
					Message: "Use `((...))` for C-style arithmetic instead of `expr`.",
					Line:    ident.Token.Line,
					Column:  ident.Token.Column,
					Level:   SeverityStyle,
				})
			}
		}
	}

	return violations
}

func init() {
	RegisterKata(ast.SimpleCommandNode, Kata{
		ID:    "ZC1010",
		Title: "Use [[ ... ]] instead of [ ... ]",
		Description: "Zsh's [[ ... ]] is more powerful and safer than [ ... ]. " +
			"It supports pattern matching, regex, and doesn't require quoting variables to prevent word splitting.",
		Severity: SeverityStyle,
		Check:    checkZC1010,
		Fix:      fixZC1010,
	})
}

// fixZC1010 rewrites a `[ … ]` test command to `[[ … ]]`. The opening
// bracket at the violation's coordinates becomes `[[`; the matching
// closing bracket on the same logical line becomes `]]`. Contents
// stay byte-identical so quoting and expansions are preserved.
//
// Bail when the shape is not a simple `[ … ]` test (e.g. second token
// is not `[`, or the logical line has no closing bracket): a
// malformed test is not safely auto-fixable.
func fixZC1010(node ast.Node, v Violation, source []byte) []FixEdit {
	cmd, ok := node.(*ast.SimpleCommand)
	if !ok {
		return nil
	}
	if cmd.Name == nil || cmd.Name.String() != "[" {
		return nil
	}
	// Bail on binary `-a` / `-o`. In `[ ]` these are POSIX AND / OR
	// connectives; `[[ ]]` has no binary `-a` / `-o` (it uses `&&` / `||`
	// and reads `-a` / `-o` as unary file-exists / option-set tests), so a
	// naive `[` -> `[[` swap turns `[ x -o y ]` into a syntax error. A
	// leading `-a` / `-o` (the first operand) is the unary form and stays
	// fixable.
	for i := 1; i < len(cmd.Arguments); i++ {
		if s := cmd.Arguments[i].String(); s == "-a" || s == "-o" {
			return nil
		}
	}
	open := LineColToByteOffset(source, v.Line, v.Column)
	if open < 0 || open >= len(source) || source[open] != '[' {
		return nil
	}
	close := findTestCloseBracket(source, open)
	if close < 0 {
		return nil
	}
	return []FixEdit{
		{Line: v.Line, Column: v.Column, Length: 1, Replace: "[["},
		offsetToEdit(source, close, 1, "]]"),
	}
}

// findTestCloseBracket returns the byte offset of the closing `]`
// that terminates a `[ … ]` test opened at open, or -1 when no clean
// close is found before an end-of-statement terminator. Single- and
// double-quoted strings, and `${…}` braces are respected so the scan
// doesn't match `]` inside `"$arr[idx]"`.
func findTestCloseBracket(source []byte, open int) int {
	st := bracketScan{}
	for i := open + 1; i < len(source); i++ {
		if next, ok := st.advance(source, i); ok {
			i = next
			continue
		}
		if st.closedAt(source, i) {
			return i
		}
		if st.terminated(source, i) {
			return -1
		}
	}
	return -1
}

type bracketScan struct {
	inSingle, inDouble bool
	braceDepth         int
	// A `[` inside the expression opens a glob character class
	// (`file[1]`, `[^[:space:]]`) and a `(` opens a glob qualifier
	// (`*(.,@[1])`). Both can contain a `]` that does not end the test, so
	// the scan has to count them.
	bracketDepth int
	parenDepth   int
}

// advance returns (newIndex, true) when the byte at i drives the scanner
// forward past quoted/escaped material without further classification.
func (s *bracketScan) advance(source []byte, i int) (int, bool) {
	c := source[i]
	switch {
	case s.inSingle:
		if c == '\'' {
			s.inSingle = false
		}
		return i, true
	case s.inDouble:
		if c == '\\' && i+1 < len(source) {
			return i + 1, true
		}
		if c == '"' {
			s.inDouble = false
		}
		return i, true
	}
	return i, false
}

// closedAt reports whether the unquoted byte at i is the matching `]`.
// Side effect: classifies opening / closing braces to track depth.
func (s *bracketScan) closedAt(source []byte, i int) bool {
	switch source[i] {
	case '\'':
		s.inSingle = true
	case '"':
		s.inDouble = true
	case '{':
		s.braceDepth++
	case '}':
		if s.braceDepth > 0 {
			s.braceDepth--
		}
	case '[':
		s.bracketDepth++
	case '(':
		s.parenDepth++
	case ')':
		if s.parenDepth > 0 {
			s.parenDepth--
		}
	case ']':
		if s.bracketDepth > 0 {
			s.bracketDepth--
			return false
		}
		if s.braceDepth == 0 && s.parenDepth == 0 {
			return true
		}
	}
	return false
}

func (s *bracketScan) terminated(source []byte, i int) bool {
	if s.inSingle || s.inDouble {
		return false
	}
	c := source[i]
	return c == '\n' || c == ';'
}

// offsetToEdit builds a FixEdit whose Line/Column correspond to the
// given byte offset inside source. Used when a Fix already has a
// byte offset but the FixEdit type expects 1-based coordinates.
func offsetToEdit(source []byte, offset, length int, replace string) FixEdit {
	line := 1
	col := 1
	for i := 0; i < offset && i < len(source); i++ {
		if source[i] == '\n' {
			line++
			col = 1
			continue
		}
		col++
	}
	return FixEdit{Line: line, Column: col, Length: length, Replace: replace}
}

func checkZC1010(node ast.Node) []Violation {
	violations := []Violation{}

	if cmd, ok := node.(*ast.SimpleCommand); ok {
		// Check if command name is "["
		if cmd.Name.String() == "[" {
			// An arithmetic comparison (`[ "$a" -eq "$b" ]`) is better
			// rewritten as `(( a == b ))` than `[[ … ]]`; ZC1003 owns that
			// advice (and the fix). Defer to it rather than stack a
			// conflicting `[[ … ]]` suggestion on the same line.
			for _, arg := range cmd.Arguments {
				switch arg.TokenLiteral() {
				case "-eq", "-ne", "-lt", "-le", "-gt", "-ge":
					return violations
				}
			}
			violations = append(violations, Violation{
				KataID:  "ZC1010",
				Message: "Use `[[ ... ]]` instead of `[ ... ]` or `test`. `[[` is safer and more powerful.",
				Line:    cmd.Token.Line,
				Column:  cmd.Token.Column,
				Level:   SeverityStyle,
			})
		}
	}

	return violations
}

var plumbingCommands = map[string]string{
	"rev-parse":    "git-rev-parse",
	"update-ref":   "git-update-ref",
	"symbolic-ref": "git-symbolic-ref",
}

func init() {
	RegisterKata(ast.SimpleCommandNode, Kata{
		ID:    "ZC1011",
		Title: "Use `git` porcelain commands instead of plumbing commands",
		Description: "Plumbing commands in `git` are designed for scripting and can be unstable. " +
			"Porcelain commands are designed for interactive use and are more stable.",
		Severity: SeverityInfo,
		Check:    checkZC1011,
	})
}

func checkZC1011(node ast.Node) []Violation {
	violations := []Violation{}

	if cmd, ok := node.(*ast.SimpleCommand); ok {
		if ident, ok := cmd.Name.(*ast.Identifier); ok {
			if ident.Value == "git" {
				for _, arg := range cmd.Arguments {
					val := getArgValue(arg)
					if _, ok := plumbingCommands[val]; ok {
						violations = append(violations, Violation{
							KataID:  "ZC1011",
							Message: "Avoid using `git` plumbing commands in scripts. They are not guaranteed to be stable.",
							Line:    ident.Token.Line,
							Column:  ident.Token.Column,
							Level:   SeverityInfo,
						})
					}
				}
			}
		}
	}

	return violations
}

func getArgValue(expr ast.Expression) string {
	switch e := expr.(type) {
	case *ast.Identifier:
		return e.Value
	case *ast.StringLiteral:
		return e.Value
	case *ast.InfixExpression:
		return getArgValue(e.Left) + e.Operator + getArgValue(e.Right)
	case *ast.ConcatenatedExpression:
		var out string
		for _, p := range e.Parts {
			out += getArgValue(p)
		}
		return out
	case *ast.PrefixExpression:
		// Special handling for prefix expressions in command args to avoid parens
		return e.Operator + getArgValue(e.Right)
	}
	return ""
}

func init() {
	RegisterKata(ast.SimpleCommandNode, Kata{
		ID:    "ZC1012",
		Title: "Use `read -r` to prevent backslash escaping",
		Description: "By default, `read` interprets backslashes as escape characters. " +
			"Use `read -r` to treat backslashes literally, which is usually what you want.",
		Severity: SeverityStyle,
		Check:    checkZC1012,
		Fix:      fixZC1012,
	})
}

// fixZC1012 inserts ` -r` directly after the `read` command name.
// Existing flags are left untouched (`read -p "x" VAR` becomes
// `read -r -p "x" VAR`) so the fix is order-preserving and idempotent
// on a second pass (the re-parse will see `-r` and detection won't
// fire).
func fixZC1012(node ast.Node, v Violation, source []byte) []FixEdit {
	cmd, ok := node.(*ast.SimpleCommand)
	if !ok {
		return nil
	}
	if cmd.Name.String() != "read" {
		return nil
	}
	nameOffset := LineColToByteOffset(source, v.Line, v.Column)
	if nameOffset < 0 {
		return nil
	}
	nameLen := IdentLenAt(source, nameOffset)
	if nameLen != len("read") {
		return nil
	}
	insertAt := nameOffset + nameLen
	insertLine, insertCol := byteOffsetToLineColZC1012(source, insertAt)
	if insertLine < 0 {
		return nil
	}
	return []FixEdit{{
		Line:    insertLine,
		Column:  insertCol,
		Length:  0,
		Replace: " -r",
	}}
}

// byteOffsetToLineColZC1012 converts a byte offset to a 1-based
// (line, column). Kept kata-local to avoid exposing a shared helper
// that the rest of the package does not yet need.
func byteOffsetToLineColZC1012(source []byte, offset int) (int, int) {
	if offset < 0 || offset > len(source) {
		return -1, -1
	}
	line := 1
	col := 1
	for i := 0; i < offset; i++ {
		if source[i] == '\n' {
			line++
			col = 1
			continue
		}
		col++
	}
	return line, col
}

func checkZC1012(node ast.Node) []Violation {
	violations := []Violation{}

	if cmd, ok := node.(*ast.SimpleCommand); ok {
		if cmd.Name.String() == "read" {
			hasR := false
			for _, arg := range cmd.Arguments {
				s := arg.String()

				// Handle PrefixExpression String() format: "(-r)" -> "-r"
				s = strings.Trim(s, "()")

				if len(s) > 0 && s[0] == '-' {
					// `-r` already governs backslash handling. The `-k`, `-q`,
					// and `-z` modes read raw characters or the editor buffer
					// and never process backslashes, so `-r` is a no-op for
					// them — flagging `read -k 1 key` or `read -q` is a false
					// positive (shellcheck SC2162 exempts the same forms).
					if strings.ContainsAny(s, "rkqz") {
						hasR = true
						break
					}
				}
			}

			if !hasR {
				violations = append(violations, Violation{
					KataID:  "ZC1012",
					Message: "Use `read -r` to read input without interpreting backslashes.",
					Line:    cmd.Token.Line,
					Column:  cmd.Token.Column,
					Level:   SeverityStyle,
				})
			}
		}
	}

	return violations
}

func init() {
	RegisterKata(ast.LetStatementNode, Kata{
		ID:    "ZC1013",
		Title: "Use `((...))` for arithmetic operations instead of `let`",
		Description: "The `let` command is a shell builtin, but the `((...))` syntax is more portable " +
			"and generally preferred for arithmetic operations in Zsh.",
		Severity: SeverityInfo,
		Check:    checkZC1013,
		Fix:      fixZC1013,
	})
}

// fixZC1013 rewrites `let NAME=EXPR` -> `(( NAME = EXPR ))`. The
// replacement spans from the `let` keyword to the end of the logical
// line (first `;`, `\n`, or EOF). The original expression text is
// preserved byte-identical so operator precedence and side effects
// match the source. Multi-assignment forms (`let a=1 b=2`) are not
// attempted — the Fix bails when the AST does not have a single
// Name/Value pair.
func fixZC1013(node ast.Node, v Violation, source []byte) []FixEdit {
	stmt, ok := node.(*ast.LetStatement)
	if !ok {
		return nil
	}
	if stmt.Name == nil || stmt.Value == nil {
		return nil
	}
	// Defer to ZC1032 when the value matches the C-style
	// increment/decrement shape so the rewrite produces the
	// idiomatic `(( i++ ))` / `(( i-- ))` form rather than the
	// generic `(( i = i+1 ))` form. Both fixes span the same source
	// range, so emitting both would lose ZC1032's narrower output to
	// the conflict resolver's deterministic tie-break.
	if _, increment := zc1032Op(stmt); increment {
		return nil
	}
	start := LineColToByteOffset(source, v.Line, v.Column)
	if start < 0 {
		return nil
	}
	// Scan for the end of the statement: first semicolon, newline,
	// or EOF.
	end := start
	for end < len(source) {
		b := source[end]
		if b == '\n' || b == ';' {
			break
		}
		end++
	}
	// `let NAME=EXPR` — after the keyword the source is NAME=EXPR.
	// Split on the first `=` to honour the original spelling (the
	// AST stores Name separately but Value.String() can lose
	// whitespace or parentheses that matter).
	prefix := "let "
	if start+len(prefix) > end {
		return nil
	}
	body := string(source[start+len(prefix) : end])
	eq := -1
	for i := 0; i < len(body); i++ {
		if body[i] == '=' {
			eq = i
			break
		}
	}
	if eq < 0 {
		return nil
	}
	// Honour a compound assignment operator (`+=`, `-=`, `*=`, `<<=`,
	// ...): the operator is the run of arithmetic operator characters
	// immediately preceding the `=`, so `i+=1` rewrites to
	// `(( i += 1 ))`, not the broken `(( i+ = 1 ))`. A plain `=`
	// leaves `op` as `"="`, preserving the original output byte-exact.
	opStart := eq
	for opStart > 0 && isArithAssignOpChar(body[opStart-1]) {
		opStart--
	}
	name := body[:opStart]
	op := body[opStart : eq+1]
	rhs := body[eq+1:]
	return []FixEdit{{
		Line:    v.Line,
		Column:  v.Column,
		Length:  end - start,
		Replace: "(( " + name + " " + op + " " + rhs + " ))",
	}}
}

// isArithAssignOpChar reports whether b can form part of a Zsh compound
// arithmetic assignment operator immediately before the `=` (e.g. the
// `+` in `+=`, or the two `<` in `<<=`).
func isArithAssignOpChar(b byte) bool {
	switch b {
	case '+', '-', '*', '/', '%', '&', '^', '|', '<', '>':
		return true
	default:
		return false
	}
}

func checkZC1013(node ast.Node) []Violation {
	stmt, ok := node.(*ast.LetStatement)
	if !ok {
		return nil
	}

	return []Violation{{
		KataID:  "ZC1013",
		Message: "Use `((...))` for arithmetic operations instead of `let`.",
		Line:    stmt.TokenLiteralNode().Line,
		Column:  stmt.TokenLiteralNode().Column,
		Level:   SeverityInfo,
	}}
}

func init() {
	RegisterKata(ast.SimpleCommandNode, Kata{
		ID:    "ZC1014",
		Title: "Use `git switch` or `git restore` instead of `git checkout`",
		Description: "The `git checkout` command can be ambiguous. `git switch` is used for switching " +
			"branches and `git restore` is used for restoring files. Using these more specific commands " +
			"can make your scripts clearer and less error-prone.",
		Severity: SeverityInfo,
		Check:    checkZC1014,
	})
}

func checkZC1014(node ast.Node) []Violation {
	violations := []Violation{}

	if cmd, ok := node.(*ast.SimpleCommand); ok {
		if name, ok := cmd.Name.(*ast.Identifier); ok && name.Value == "git" {
			if len(cmd.Arguments) > 0 {
				if arg, ok := cmd.Arguments[0].(*ast.Identifier); ok && arg.Value == "checkout" {
					violations = append(violations, Violation{
						KataID:  "ZC1014",
						Message: "Use `git switch` or `git restore` instead of the ambiguous `git checkout`.",
						Line:    name.Token.Line,
						Column:  name.Token.Column,
						Level:   SeverityInfo,
					})
				}
			}
		}
	}

	return violations
}

func init() {
	RegisterKata(ast.CommandSubstitutionNode, Kata{
		ID:    "ZC1015",
		Title: "Use `$(...)` for command substitution instead of backticks",
		Description: "The `$(...)` syntax is the modern, recommended way to perform command substitution. " +
			"It is more readable and can be nested easily, unlike backticks.",
		Severity: SeverityStyle,
		Check:    checkZC1015,
		Fix:      fixZC1002,
	})
}

func checkZC1015(node ast.Node) []Violation {
	violations := []Violation{}

	if cs, ok := node.(*ast.CommandSubstitution); ok {
		violations = append(violations, Violation{
			KataID:  "ZC1015",
			Message: "Use `$(...)` for command substitution instead of backticks.",
			Line:    cs.Token.Line,
			Column:  cs.Token.Column,
			Level:   SeverityStyle,
		})
	}

	return violations
}

func init() {
	RegisterKata(ast.SimpleCommandNode, Kata{
		ID:    "ZC1016",
		Title: "Use `read -s` when reading sensitive information",
		Description: "When asking for passwords or secrets, use `read -s` to prevent " +
			"the input from being echoed to the terminal.",
		Severity: SeverityStyle,
		Check:    checkZC1016,
		Fix:      fixZC1016,
	})
}

// fixZC1016 inserts ` -s` after the `read` command name. The detector
// gates on the absence of `-s` in any flag bundle, so the insertion
// is idempotent on a re-run.
func fixZC1016(node ast.Node, v Violation, source []byte) []FixEdit {
	cmd, ok := node.(*ast.SimpleCommand)
	if !ok {
		return nil
	}
	if cmd.Name == nil || cmd.Name.String() != "read" {
		return nil
	}
	nameOff := LineColToByteOffset(source, v.Line, v.Column)
	if nameOff < 0 || IdentLenAt(source, nameOff) != len("read") {
		return nil
	}
	insertAt := nameOff + len("read")
	insLine, insCol := offsetLineColZC1016(source, insertAt)
	if insLine < 0 {
		return nil
	}
	return []FixEdit{{
		Line:    insLine,
		Column:  insCol,
		Length:  0,
		Replace: " -s",
	}}
}

func offsetLineColZC1016(source []byte, offset int) (int, int) {
	if offset < 0 || offset > len(source) {
		return -1, -1
	}
	line := 1
	col := 1
	for i := 0; i < offset; i++ {
		if source[i] == '\n' {
			line++
			col = 1
			continue
		}
		col++
	}
	return line, col
}

func checkZC1016(node ast.Node) []Violation {
	cmd, ok := node.(*ast.SimpleCommand)
	if !ok {
		return nil
	}

	if cmd.Name.String() != "read" {
		return nil
	}

	hasS := false

	// Check flags
	for _, arg := range cmd.Arguments {
		argStr := arg.String()
		// Remove quotes if present
		argStr = strings.Trim(argStr, "\"'")
		if strings.HasPrefix(argStr, "-") {
			if strings.Contains(argStr, "s") {
				hasS = true
			}
		}
	}

	if hasS {
		return nil
	}

	// `-s` (hide typed input) is meaningless when `read` takes its stdin
	// from a file or here-string: there is no terminal echo to suppress.
	// `read secret < file` and here-string forms read data, not a prompt.
	if zc1016HasStdinRedirection(cmd.Arguments) {
		return nil
	}

	violations := []Violation{}

	for _, arg := range cmd.Arguments {
		// Skip flags
		argStr := arg.String()
		argStrClean := strings.Trim(argStr, "\"'")
		if strings.HasPrefix(argStrClean, "-") {
			continue
		}

		// Handle Zsh read syntax: variable?prompt
		parts := strings.Split(argStr, "?")
		varName := strings.TrimSpace(parts[0])
		varName = strings.Trim(varName, "'\"")

		if zc1016IsSensitiveName(varName) {
			violations = append(violations, Violation{
				KataID:  "ZC1016",
				Message: "Use `read -s` to hide input when reading sensitive variable '" + varName + "'.",
				Line:    cmd.TokenLiteralNode().Line,
				Column:  cmd.TokenLiteralNode().Column,
				Level:   SeverityStyle,
			})
		}
	}

	return violations
}

// zc1016SensitiveNames lists the whole variable names that name a
// secret. Matching is whole-name (case-insensitive), so `monkey`,
// `keyword`, and `keys` are not mistaken for a secret.
var zc1016SensitiveNames = map[string]struct{}{
	"password": {}, "passwd": {}, "secret": {}, "secret_key": {},
	"token": {}, "auth_token": {}, "access_token": {},
	"apikey": {}, "api_key": {}, "passphrase": {}, "credential": {},
}

// zc1016IsSensitiveName reports whether varName is, as a whole name, a
// known secret variable. The match is exact on the lower-cased name
// rather than a substring, to avoid flagging `monkey` (contains `key`)
// or `keyword`.
func zc1016IsSensitiveName(varName string) bool {
	_, ok := zc1016SensitiveNames[strings.ToLower(varName)]
	return ok
}

// zc1016HasStdinRedirection reports whether the read command's argument
// list carries a stdin redirection (`<`, `<<<`, `<<`, `0<`). Such a
// redirection is parsed into the argument list as a `<`-prefixed token,
// so `-s` would have no terminal input to mask.
func zc1016HasStdinRedirection(args []ast.Expression) bool {
	for _, arg := range args {
		s := strings.Trim(arg.String(), "\"'")
		if s == "<" || s == "<<<" || s == "<<" || s == "0<" {
			return true
		}
	}
	return false
}

func init() {
	RegisterKata(ast.SimpleCommandNode, Kata{
		ID:    "ZC1017",
		Title: "Use `print -r` to print strings literally",
		Description: "The `print` command interprets backslash escape sequences by default. " +
			"To print a string literally, use the `-r` option.",
		Severity: SeverityStyle,
		Check:    checkZC1017,
		Fix:      fixZC1017,
	})
}

// fixZC1017 inserts ` -r` directly after the `print` command name.
// Existing flags are left in place, mirroring ZC1012's `read -r`
// insertion: `print "x"` becomes `print -r "x"`, `print -n "x"`
// becomes `print -r -n "x"`. Idempotent on a second pass — once
// `-r` appears among the flags the detector no longer fires.
func fixZC1017(node ast.Node, v Violation, source []byte) []FixEdit {
	cmd, ok := node.(*ast.SimpleCommand)
	if !ok {
		return nil
	}
	name, ok := cmd.Name.(*ast.Identifier)
	if !ok || name.Value != "print" {
		return nil
	}
	nameOffset := LineColToByteOffset(source, v.Line, v.Column)
	if nameOffset < 0 {
		return nil
	}
	nameLen := IdentLenAt(source, nameOffset)
	if nameLen != len("print") {
		return nil
	}
	insertAt := nameOffset + nameLen
	insLine, insCol := byteOffsetToLineColZC1017(source, insertAt)
	if insLine < 0 {
		return nil
	}
	return []FixEdit{{
		Line:    insLine,
		Column:  insCol,
		Length:  0,
		Replace: " -r",
	}}
}

func byteOffsetToLineColZC1017(source []byte, offset int) (int, int) {
	if offset < 0 || offset > len(source) {
		return -1, -1
	}
	line := 1
	col := 1
	for i := 0; i < offset; i++ {
		if source[i] == '\n' {
			line++
			col = 1
			continue
		}
		col++
	}
	return line, col
}

func checkZC1017(node ast.Node) []Violation {
	violations := []Violation{}

	if cmd, ok := node.(*ast.SimpleCommand); ok {
		if name, ok := cmd.Name.(*ast.Identifier); ok && name.Value == "print" {
			hasRFlag := false
			hasEscape := false
			for _, arg := range cmd.Arguments {
				argStr := arg.String()
				if strings.HasPrefix(argStr, "-") && strings.Contains(argStr, "r") {
					hasRFlag = true
					break
				}
				if zc1017HasEscapeSequence(arg) {
					hasEscape = true
				}
			}
			// `-r` already suppresses escape processing. Without `-r`, only an
			// argument that actually carries a backslash escape (`\t`, `\n`,
			// `\e`, `\\`, …) is affected — `print -P "%F{green}…"` (prompt
			// escapes, untouched by `-r`), `print -l -- $x`, and
			// `print "${cmd}"` have no backslash and are not at risk. Fire
			// only when a real escape sequence is present.
			if !hasRFlag && hasEscape {
				violations = append(violations, Violation{
					KataID:  "ZC1017",
					Message: "Use `print -r` to print strings literally.",
					Line:    name.Token.Line,
					Column:  name.Token.Column,
					Level:   SeverityStyle,
				})
			}
		}
	}

	return violations
}

// zc1017HasEscapeSequence reports whether the argument is a string literal
// carrying a backslash escape that `print` would interpret without `-r`
// (`\t`, `\n`, `\e`, `\\`, `\0NNN`, etc.). Bare words, flags, and
// escape-free strings return false so the kata stays quiet on
// `print -P "%F{green}…"`, `print -l -- $x`, and `print "${cmd}"`.
func zc1017HasEscapeSequence(arg ast.Node) bool {
	str, ok := arg.(*ast.StringLiteral)
	if !ok {
		return false
	}
	v := str.Value
	for i := 0; i+1 < len(v); i++ {
		if v[i] == '\\' {
			return true
		}
	}
	return false
}

// Issue #343: ZC1018 fires on the same input as the canonical
// ZC1009 with overlapping advice. Stubbed to a no-op so legacy
// `disabled_katas` lists keep parsing; the detection now lives in
// ZC1009.

func init() {
	RegisterKata(ast.SimpleCommandNode, Kata{
		ID:          "ZC1018",
		Title:       "Superseded by ZC1009 — retired duplicate",
		Severity:    SeverityStyle,
		Description: "Retained as a no-op stub so legacy `.zshellcheckrc` files that disable this ID keep parsing. See https://github.com/afadesigns/zshellcheck/issues/343 for context; the canonical detection lives in ZC1009.",
		Check:       checkZC1018,
	})
}

func checkZC1018(ast.Node) []Violation {
	return nil
}

// Issue #342: ZC1019 fires on the same input as the canonical
// ZC1005 with overlapping advice. Stubbed to a no-op so legacy
// `disabled_katas` lists keep parsing; the detection now lives in
// ZC1005.

func init() {
	RegisterKata(ast.SimpleCommandNode, Kata{
		ID:          "ZC1019",
		Title:       "Superseded by ZC1005 — retired duplicate",
		Severity:    SeverityStyle,
		Description: "Retained as a no-op stub so legacy `.zshellcheckrc` files that disable this ID keep parsing. See https://github.com/afadesigns/zshellcheck/issues/342 for context; the canonical detection lives in ZC1005.",
		Check:       checkZC1019,
	})
}

func checkZC1019(ast.Node) []Violation {
	return nil
}

func init() {
	RegisterKata(ast.SimpleCommandNode, Kata{
		ID:    "ZC1020",
		Title: "Use `[[ ... ]]` for tests instead of `test`",
		Description: "The `test` command is an external command and may not be available on all systems. " +
			"The `[[...]]` construct is a Zsh keyword, offering safer and more powerful conditional " +
			"expressions than the traditional `test` command.",
		Severity: SeverityStyle,
		Check:    checkZC1020,
		Fix:      fixZC1293,
	})
}

func checkZC1020(node ast.Node) []Violation {
	violations := []Violation{}

	if cmd, ok := node.(*ast.SimpleCommand); ok {
		if ident, ok := cmd.Name.(*ast.Identifier); ok {
			if ident.Value == "test" {
				violations = append(violations, Violation{
					KataID:  "ZC1020",
					Message: "Use `[[ ... ]]` for tests instead of `test`.",
					Line:    ident.Token.Line,
					Column:  ident.Token.Column,
					Level:   SeverityStyle,
				})
			}
		}
	}

	return violations
}

func init() {
	RegisterKata(ast.SimpleCommandNode, Kata{
		ID:    "ZC1021",
		Title: "Use symbolic permissions with `chmod` instead of octal",
		Description: "Symbolic permissions (e.g., `u+x`) are more readable and less error-prone than " +
			"octal permissions (e.g., `755`).",
		Severity: SeverityStyle,
		Check:    checkZC1021,
	})
}

func checkZC1021(node ast.Node) []Violation {
	violations := []Violation{}

	if cmd, ok := node.(*ast.SimpleCommand); ok {
		if name, ok := cmd.Name.(*ast.Identifier); ok && name.Value == "chmod" {
			for _, arg := range cmd.Arguments {
				if _, ok := arg.(*ast.IntegerLiteral); ok {
					violations = append(violations, Violation{
						KataID:  "ZC1021",
						Message: "Use symbolic permissions with `chmod` instead of octal.",
						Line:    name.Token.Line,
						Column:  name.Token.Column,
						Level:   SeverityStyle,
					})
					break
				}
			}
		}
	}

	return violations
}

func init() {
	RegisterKata(ast.LetStatementNode, Kata{
		ID:    "ZC1022",
		Title: "Use `$((...))` for arithmetic expansion",
		Description: "The `$((...))` syntax is the modern, recommended way to perform arithmetic expansion. " +
			"It is more readable and can be nested easily, unlike `let`.",
		Severity: SeverityStyle,
		Check:    checkZC1022,
		// Reuse ZC1013's `let NAME=EXPR` → `(( NAME = EXPR ))` rewrite.
		// For a standalone arithmetic statement the `(( ))` command
		// form is the right shape; the `$((...))` text in the message
		// reads as the broader "use Zsh arithmetic" recommendation.
		Fix: fixZC1013,
	})
}

func checkZC1022(node ast.Node) []Violation {
	violations := []Violation{}

	if let, ok := node.(*ast.LetStatement); ok {
		violations = append(violations, Violation{
			KataID:  "ZC1022",
			Message: "Use `$((...))` for arithmetic expansion instead of `let`.",
			Line:    let.Token.Line,
			Column:  let.Token.Column,
			Level:   SeverityStyle,
		})
	}

	return violations
}

// Per issue #345: ZC1023–ZC1029, ZC1033, ZC1035 were identical copies of
// the canonical ZC1022 `let` detection, each emitting the same violation
// on the same input. Ten fires per `let` line inflated user-visible noise.
// Project rule ("once committed, fix — don't remove") keeps the IDs alive
// as no-op stubs so existing `disabled_katas` lists that reference them
// keep parsing, but the duplicate detection is retired in favour of
// ZC1022.

func init() {
	RegisterKata(ast.LetStatementNode, Kata{
		ID:          "ZC1023",
		Title:       "Superseded by ZC1022 — retired duplicate `let` detector",
		Severity:    SeverityStyle,
		Description: "Retained as a no-op stub so legacy `.zshellcheckrc` files that disable this ID keep parsing. The canonical `let` → `$((...))` guidance lives in ZC1022; see https://github.com/afadesigns/zshellcheck/issues/345.",
		Check:       checkZC1023,
	})
}

func checkZC1023(ast.Node) []Violation {
	return nil
}

// Per issue #345: ZC1023–ZC1029, ZC1033, ZC1035 were identical copies of
// the canonical ZC1022 `let` detection, each emitting the same violation
// on the same input. Ten fires per `let` line inflated user-visible noise.
// Project rule ("once committed, fix — don't remove") keeps the IDs alive
// as no-op stubs so existing `disabled_katas` lists that reference them
// keep parsing, but the duplicate detection is retired in favour of
// ZC1022.

func init() {
	RegisterKata(ast.LetStatementNode, Kata{
		ID:          "ZC1024",
		Title:       "Superseded by ZC1022 — retired duplicate `let` detector",
		Severity:    SeverityStyle,
		Description: "Retained as a no-op stub so legacy `.zshellcheckrc` files that disable this ID keep parsing. The canonical `let` → `$((...))` guidance lives in ZC1022; see https://github.com/afadesigns/zshellcheck/issues/345.",
		Check:       checkZC1024,
	})
}

func checkZC1024(ast.Node) []Violation {
	return nil
}

// Per issue #345: ZC1023–ZC1029, ZC1033, ZC1035 were identical copies of
// the canonical ZC1022 `let` detection, each emitting the same violation
// on the same input. Ten fires per `let` line inflated user-visible noise.
// Project rule ("once committed, fix — don't remove") keeps the IDs alive
// as no-op stubs so existing `disabled_katas` lists that reference them
// keep parsing, but the duplicate detection is retired in favour of
// ZC1022.

func init() {
	RegisterKata(ast.LetStatementNode, Kata{
		ID:          "ZC1025",
		Title:       "Superseded by ZC1022 — retired duplicate `let` detector",
		Severity:    SeverityStyle,
		Description: "Retained as a no-op stub so legacy `.zshellcheckrc` files that disable this ID keep parsing. The canonical `let` → `$((...))` guidance lives in ZC1022; see https://github.com/afadesigns/zshellcheck/issues/345.",
		Check:       checkZC1025,
	})
}

func checkZC1025(ast.Node) []Violation {
	return nil
}

// Per issue #345: ZC1023–ZC1029, ZC1033, ZC1035 were identical copies of
// the canonical ZC1022 `let` detection, each emitting the same violation
// on the same input. Ten fires per `let` line inflated user-visible noise.
// Project rule ("once committed, fix — don't remove") keeps the IDs alive
// as no-op stubs so existing `disabled_katas` lists that reference them
// keep parsing, but the duplicate detection is retired in favour of
// ZC1022.

func init() {
	RegisterKata(ast.LetStatementNode, Kata{
		ID:          "ZC1026",
		Title:       "Superseded by ZC1022 — retired duplicate `let` detector",
		Severity:    SeverityStyle,
		Description: "Retained as a no-op stub so legacy `.zshellcheckrc` files that disable this ID keep parsing. The canonical `let` → `$((...))` guidance lives in ZC1022; see https://github.com/afadesigns/zshellcheck/issues/345.",
		Check:       checkZC1026,
	})
}

func checkZC1026(ast.Node) []Violation {
	return nil
}

// Per issue #345: ZC1023–ZC1029, ZC1033, ZC1035 were identical copies of
// the canonical ZC1022 `let` detection, each emitting the same violation
// on the same input. Ten fires per `let` line inflated user-visible noise.
// Project rule ("once committed, fix — don't remove") keeps the IDs alive
// as no-op stubs so existing `disabled_katas` lists that reference them
// keep parsing, but the duplicate detection is retired in favour of
// ZC1022.

func init() {
	RegisterKata(ast.LetStatementNode, Kata{
		ID:          "ZC1027",
		Title:       "Superseded by ZC1022 — retired duplicate `let` detector",
		Severity:    SeverityStyle,
		Description: "Retained as a no-op stub so legacy `.zshellcheckrc` files that disable this ID keep parsing. The canonical `let` → `$((...))` guidance lives in ZC1022; see https://github.com/afadesigns/zshellcheck/issues/345.",
		Check:       checkZC1027,
	})
}

func checkZC1027(ast.Node) []Violation {
	return nil
}

// Per issue #345: ZC1023–ZC1029, ZC1033, ZC1035 were identical copies of
// the canonical ZC1022 `let` detection, each emitting the same violation
// on the same input. Ten fires per `let` line inflated user-visible noise.
// Project rule ("once committed, fix — don't remove") keeps the IDs alive
// as no-op stubs so existing `disabled_katas` lists that reference them
// keep parsing, but the duplicate detection is retired in favour of
// ZC1022.

func init() {
	RegisterKata(ast.LetStatementNode, Kata{
		ID:          "ZC1028",
		Title:       "Superseded by ZC1022 — retired duplicate `let` detector",
		Severity:    SeverityStyle,
		Description: "Retained as a no-op stub so legacy `.zshellcheckrc` files that disable this ID keep parsing. The canonical `let` → `$((...))` guidance lives in ZC1022; see https://github.com/afadesigns/zshellcheck/issues/345.",
		Check:       checkZC1028,
	})
}

func checkZC1028(ast.Node) []Violation {
	return nil
}

// Per issue #345: ZC1023–ZC1029, ZC1033, ZC1035 were identical copies of
// the canonical ZC1022 `let` detection, each emitting the same violation
// on the same input. Ten fires per `let` line inflated user-visible noise.
// Project rule ("once committed, fix — don't remove") keeps the IDs alive
// as no-op stubs so existing `disabled_katas` lists that reference them
// keep parsing, but the duplicate detection is retired in favour of
// ZC1022.

func init() {
	RegisterKata(ast.LetStatementNode, Kata{
		ID:          "ZC1029",
		Title:       "Superseded by ZC1022 — retired duplicate `let` detector",
		Severity:    SeverityStyle,
		Description: "Retained as a no-op stub so legacy `.zshellcheckrc` files that disable this ID keep parsing. The canonical `let` → `$((...))` guidance lives in ZC1022; see https://github.com/afadesigns/zshellcheck/issues/345.",
		Check:       checkZC1029,
	})
}

func checkZC1029(ast.Node) []Violation {
	return nil
}

func init() {
	RegisterKata(ast.SimpleCommandNode, Kata{
		ID:    "ZC1030",
		Title: "Use `printf` instead of `echo`",
		Description: "The `echo` command's behavior can be inconsistent across different shells and " +
			"environments, especially with flags and escape sequences. `printf` provides more reliable " +
			"and portable string formatting.",
		Severity: SeverityStyle,
		Check:    checkZC1030,
	})
}

func checkZC1030(node ast.Node) []Violation {
	cmd, ok := node.(*ast.SimpleCommand)
	if !ok {
		return nil
	}

	if cmd.Name == nil || cmd.Name.TokenLiteral() != "echo" {
		return nil
	}

	// The `echo` replacement advice is consolidated under ZC1037
	// (`print -r --`, the idiomatic Zsh builtin, which carries the
	// auto-fix). Emitting a second `printf` suggestion on the same line
	// only produced a divergent double finding, so defer entirely.
	return nil
}

func init() {
	RegisterKata(ast.ShebangNode, Kata{
		ID:    "ZC1031",
		Title: "Use `#!/usr/bin/env zsh` for portability",
		Description: "Using `#!/usr/bin/env zsh` is more portable than `#!/bin/zsh` because it searches " +
			"for the `zsh` executable in the user's `PATH`.",
		Severity: SeverityInfo,
		Check:    checkZC1031,
		Fix:      fixZC1031,
	})
}

// fixZC1031 rewrites `#!/bin/zsh` to `#!/usr/bin/env zsh` in the
// shebang line. Span-aware: replaces the whole `#!/bin/zsh` run as a
// single edit at column 1, line 1.
func fixZC1031(node ast.Node, v Violation, source []byte) []FixEdit {
	shebang, ok := node.(*ast.Shebang)
	if !ok {
		return nil
	}
	if shebang.Path != "#!/bin/zsh" {
		return nil
	}
	return []FixEdit{{
		Line:    v.Line,
		Column:  v.Column,
		Length:  len("#!/bin/zsh"),
		Replace: "#!/usr/bin/env zsh",
	}}
}

func checkZC1031(node ast.Node) []Violation {
	violations := []Violation{}

	if shebang, ok := node.(*ast.Shebang); ok {
		if shebang.Path == "#!/bin/zsh" {
			violations = append(violations, Violation{
				KataID:  "ZC1031",
				Message: "Use `#!/usr/bin/env zsh` for portability instead of `#!/bin/zsh`.",
				Line:    1,
				Column:  1,
				Level:   SeverityInfo,
			})
		}
	}

	return violations
}

func init() {
	RegisterKata(ast.LetStatementNode, Kata{
		ID:    "ZC1032",
		Title: "Use `((...))` for C-style incrementing",
		Description: "Instead of `let i=i+1` or `let i=i-1`, you can use the more concise and idiomatic " +
			"C-style increment `(( i++ ))` / decrement `(( i-- ))` in Zsh.",
		Severity: SeverityStyle,
		Check:    checkZC1032,
		Fix:      fixZC1032,
	})
}

// zc1032Op classifies the let-statement value as either an increment
// (`name + 1`) or decrement (`name - 1`). Returns the C-style suffix
// (`++` / `--`) and true on match; empty string and false otherwise.
//
// The Zsh lexer treats `-` as an identifier byte, so `let i=i-1`
// parses as a single Identifier value `i-1` rather than an
// InfixExpression. The detector handles both shapes:
//   - InfixExpression: `i + 1` (operator `+`, integer literal 1).
//   - Identifier with `NAME-1` literal: synthetic decrement form.
func zc1032Op(stmt *ast.LetStatement) (string, bool) {
	if stmt == nil || stmt.Name == nil {
		return "", false
	}
	if infix, ok := stmt.Value.(*ast.InfixExpression); ok {
		leftIdent, ok := infix.Left.(*ast.Identifier)
		if !ok {
			return "", false
		}
		rightInt, ok := infix.Right.(*ast.IntegerLiteral)
		if !ok {
			return "", false
		}
		if stmt.Name.Value != leftIdent.Value || rightInt.Value != 1 {
			return "", false
		}
		switch infix.Operator {
		case "+":
			return "++", true
		case "-":
			return "--", true
		}
		return "", false
	}
	if ident, ok := stmt.Value.(*ast.Identifier); ok {
		want := stmt.Name.Value + "-1"
		if ident.Value == want {
			return "--", true
		}
	}
	return "", false
}

// fixZC1032 rewrites `let NAME=NAME+1` / `let NAME=NAME-1` into the
// C-style `(( NAME++ ))` / `(( NAME-- ))` arithmetic form. The
// replacement spans from the `let` keyword to the end of the logical
// line (first `;`, `\n`, or EOF). Bails when the AST does not match
// the increment/decrement shape so the fix stays unambiguous and
// idempotent on a re-run (the rewritten form is no longer a
// LetStatement).
func fixZC1032(node ast.Node, v Violation, source []byte) []FixEdit {
	stmt, ok := node.(*ast.LetStatement)
	if !ok {
		return nil
	}
	suffix, ok := zc1032Op(stmt)
	if !ok {
		return nil
	}
	start := LineColToByteOffset(source, v.Line, v.Column)
	if start < 0 {
		return nil
	}
	end := start
	for end < len(source) {
		b := source[end]
		if b == '\n' || b == ';' {
			break
		}
		end++
	}
	return []FixEdit{{
		Line:    v.Line,
		Column:  v.Column,
		Length:  end - start,
		Replace: "(( " + stmt.Name.Value + suffix + " ))",
	}}
}

func checkZC1032(node ast.Node) []Violation {
	letStmt, ok := node.(*ast.LetStatement)
	if !ok {
		return nil
	}
	suffix, ok := zc1032Op(letStmt)
	if !ok {
		return nil
	}
	msg := "Use `(( " + letStmt.Name.Value + suffix + " ))` for C-style "
	if suffix == "++" {
		msg += "incrementing instead of `let " + letStmt.Name.Value + "=" + letStmt.Name.Value + "+1`."
	} else {
		msg += "decrementing instead of `let " + letStmt.Name.Value + "=" + letStmt.Name.Value + "-1`."
	}
	return []Violation{{
		KataID:  "ZC1032",
		Message: msg,
		Line:    letStmt.Token.Line,
		Column:  letStmt.Token.Column,
		Level:   SeverityStyle,
	}}
}

// Per issue #345: ZC1023–ZC1029, ZC1033, ZC1035 were identical copies of
// the canonical ZC1022 `let` detection, each emitting the same violation
// on the same input. Ten fires per `let` line inflated user-visible noise.
// Project rule ("once committed, fix — don't remove") keeps the IDs alive
// as no-op stubs so existing `disabled_katas` lists that reference them
// keep parsing, but the duplicate detection is retired in favour of
// ZC1022.

func init() {
	RegisterKata(ast.LetStatementNode, Kata{
		ID:          "ZC1033",
		Title:       "Superseded by ZC1022 — retired duplicate `let` detector",
		Severity:    SeverityStyle,
		Description: "Retained as a no-op stub so legacy `.zshellcheckrc` files that disable this ID keep parsing. The canonical `let` → `$((...))` guidance lives in ZC1022; see https://github.com/afadesigns/zshellcheck/issues/345.",
		Check:       checkZC1033,
	})
}

func checkZC1033(ast.Node) []Violation {
	return nil
}

func init() {
	RegisterKata(ast.ExpressionStatementNode, Kata{
		ID:    "ZC1034",
		Title: "Use `command -v` instead of `which`",
		Description: "`which` is an external command and may not be available or consistent across all " +
			"systems. `command -v` is a POSIX standard and a shell builtin, making it more portable " +
			"and reliable for checking if a command exists.",
		Severity: SeverityStyle,
		Check:    checkZC1034,
		Fix:      fixZC1034,
	})
}

// fixZC1034 rewrites `which` to `command -v` at the command name
// position inside an ExpressionStatement. Single replacement — arguments
// stay untouched.
func fixZC1034(node ast.Node, v Violation, source []byte) []FixEdit {
	es, ok := node.(*ast.ExpressionStatement)
	if !ok {
		return nil
	}
	cmd, ok := es.Expression.(*ast.SimpleCommand)
	if !ok {
		return nil
	}
	if cmd.Name == nil || cmd.Name.TokenLiteral() != "which" {
		return nil
	}
	return []FixEdit{{
		Line:    v.Line,
		Column:  v.Column,
		Length:  len("which"),
		Replace: "command -v",
	}}
}

func checkZC1034(node ast.Node) []Violation {
	violations := []Violation{}

	if es, ok := node.(*ast.ExpressionStatement); ok {
		if cmd, ok := es.Expression.(*ast.SimpleCommand); ok {
			if cmd.Name.TokenLiteral() == "which" {
				violations = append(violations, Violation{
					KataID:  "ZC1034",
					Message: "Use `command -v` instead of `which` for portability.",
					Line:    cmd.Token.Line,
					Column:  cmd.Token.Column,
					Level:   SeverityStyle,
				})
			}
		}
	}

	return violations
}

// Per issue #345: ZC1023–ZC1029, ZC1033, ZC1035 were identical copies of
// the canonical ZC1022 `let` detection, each emitting the same violation
// on the same input. Ten fires per `let` line inflated user-visible noise.
// Project rule ("once committed, fix — don't remove") keeps the IDs alive
// as no-op stubs so existing `disabled_katas` lists that reference them
// keep parsing, but the duplicate detection is retired in favour of
// ZC1022.

func init() {
	RegisterKata(ast.LetStatementNode, Kata{
		ID:          "ZC1035",
		Title:       "Superseded by ZC1022 — retired duplicate `let` detector",
		Severity:    SeverityStyle,
		Description: "Retained as a no-op stub so legacy `.zshellcheckrc` files that disable this ID keep parsing. The canonical `let` → `$((...))` guidance lives in ZC1022; see https://github.com/afadesigns/zshellcheck/issues/345.",
		Check:       checkZC1035,
	})
}

func checkZC1035(ast.Node) []Violation {
	return nil
}

func init() {
	RegisterKata(ast.SimpleCommandNode, Kata{
		ID:    "ZC1036",
		Title: "Prefer `[[ ... ]]` over `test` command",
		Description: "The `[[ ... ]]` construct is a more powerful and safer alternative to the `test` " +
			"command (or `[ ... ]`) for conditional expressions in modern shells. It handles word " +
			"splitting and globbing more intuitively and supports advanced features like regex matching.",
		Severity: SeverityStyle,
		Check:    checkZC1036,
		Fix:      fixZC1293,
	})
}

func checkZC1036(node ast.Node) []Violation {
	violations := []Violation{}

	if cmd, ok := node.(*ast.SimpleCommand); ok {
		if cmd.Name.TokenLiteral() == "test" {
			violations = append(violations, Violation{
				KataID:  "ZC1036",
				Message: "Prefer `[[ ... ]]` over `test` command for conditional expressions.",
				Line:    cmd.Token.Line,
				Column:  cmd.Token.Column,
				Level:   SeverityStyle,
			})
		}
	}

	return violations
}

func init() {
	RegisterKata(ast.SimpleCommandNode, Kata{
		ID:    "ZC1037",
		Title: "Use 'print -r --' for variable expansion",
		Description: "Using 'echo' to print strings containing variables can lead to unexpected behavior " +
			"if the variable contains special characters or flags. A safer, more reliable alternative " +
			"is 'print -r --'.",
		Severity: SeverityStyle,
		Check:    checkZC1037,
		// Reuse ZC1092's `echo` → `print -r --` rewrite. The detector
		// here is a stricter subset (only fires when echo prints a
		// variable expansion) but the rewrite is identical; the
		// conflict resolver dedupes overlapping edits.
		Fix: fixZC1092,
	})
}

func checkZC1037(node ast.Node) []Violation {
	cmd, ok := node.(*ast.SimpleCommand)
	if !ok || cmd.Name == nil {
		return nil
	}

	if cmd.Name.TokenLiteral() != "echo" {
		return nil
	}

	// ZC1037 is the single canonical `echo` → `print -r --` recommendation
	// for Zsh: `print -r --` is the idiomatic, option-safe replacement.
	// It carries the auto-fix and fires on every `echo`. ZC1030 (printf)
	// and ZC1092 (generic "prefer print") defer to it so a single `echo`
	// no longer stacks two or three divergent suggestions on one line.
	return []Violation{
		{
			KataID:  "ZC1037",
			Message: "Use `print -r --` instead of `echo`. `echo` behaviour varies with options and escape handling; `print -r --` is the reliable Zsh builtin.",
			Line:    cmd.Token.Line,
			Column:  cmd.Token.Column,
			Level:   SeverityStyle,
		},
	}
}

func init() {
	RegisterKata(ast.InfixExpressionNode, Kata{
		ID:    "ZC1038",
		Title: "Avoid useless use of cat",
		Description: "Using `cat file | command` is unnecessary and inefficient. " +
			"Most commands can read from a file directly, e.g., `command file`. " +
			"If not, you can use input redirection: `command < file`.",
		Severity: SeverityStyle,
		Check:    checkZC1038,
	})
}

func checkZC1038(node ast.Node) []Violation {
	violations := []Violation{}

	infix, ok := node.(*ast.InfixExpression)
	if !ok {
		return violations
	}

	if infix.Operator != "|" {
		return violations
	}

	cmd, ok := infix.Left.(*ast.SimpleCommand)
	if !ok {
		return violations
	}

	ident, ok := cmd.Name.(*ast.Identifier)
	if !ok {
		return violations
	}

	if ident.Value != "cat" {
		return violations
	}

	// cat must have exactly one argument to be considered a "useless use" in this context.
	// cat without args reads from stdin (valid pipe).
	// cat with multiple args concatenates (valid use).
	if len(cmd.Arguments) == 1 {
		violations = append(violations, Violation{
			KataID: "ZC1038",
			Message: "Avoid useless use of cat. " +
				"Prefer `command file` or `command < file` over `cat file | command`.",
			Line:   ident.Token.Line,
			Column: ident.Token.Column,
			Level:  SeverityStyle,
		})
	}

	return violations
}

func init() {
	RegisterKata(ast.SimpleCommandNode, Kata{
		ID:    "ZC1039",
		Title: "Avoid `rm` with root path",
		Description: "Running `rm` on the root directory `/` is dangerous. " +
			"Ensure you are not deleting the entire filesystem.",
		Severity: SeverityWarning,
		Check:    checkZC1039,
	})
}

func checkZC1039(node ast.Node) []Violation {
	cmd, ok := node.(*ast.SimpleCommand)
	if !ok {
		return nil
	}

	// Check if command is rm
	if cmdName, ok := cmd.Name.(*ast.Identifier); !ok || cmdName.Value != "rm" {
		return nil
	}

	violations := []Violation{}

	for _, arg := range cmd.Arguments {
		// Bare `/` argument arrives as an Identifier with Value "/"
		// after the SLASH prefix registration; quoted forms arrive
		// as StringLiteral. Cover both shapes.
		var val string
		var line, col int
		switch n := arg.(type) {
		case *ast.StringLiteral:
			val = strings.Trim(n.Value, "\"'")
			line, col = n.Token.Line, n.Token.Column
		case *ast.Identifier:
			val = n.Value
			line, col = n.Token.Line, n.Token.Column
		}
		if val == "/" {
			violations = append(violations, Violation{
				KataID:  "ZC1039",
				Message: "Avoid `rm` on the root directory `/`. This is highly dangerous.",
				Line:    line,
				Column:  col,
				Level:   SeverityWarning,
			})
		}
	}

	return violations
}

func init() {
	RegisterKata(ast.ForLoopStatementNode, Kata{
		ID:    "ZC1040",
		Title: "Use (N) nullglob qualifier for globs in loops",
		Description: "In Zsh, a glob that matches nothing (e.g., `*.txt`) will cause an error by default. " +
			"Use the `(N)` glob qualifier to make it null (empty) if no matches found, preventing the error.",
		Severity: SeverityStyle,
		Check:    checkZC1040,
		Fix:      fixZC1040,
	})
}

// fixZC1040 appends `(N)` after a glob pattern in a `for` loop item
// list, turning `for f in *.txt` into `for f in *.txt(N)` so an
// empty match produces an empty iterator instead of an error.
// Span scanning ends at the first unescaped whitespace / delimiter.
func fixZC1040(_ ast.Node, v Violation, source []byte) []FixEdit {
	start := LineColToByteOffset(source, v.Line, v.Column)
	if start < 0 || start >= len(source) {
		return nil
	}
	argLen := unquotedArgLen(source, start)
	if argLen == 0 {
		return nil
	}
	end := start + argLen
	// Double-qualify guard: if the pattern's source span already carries a
	// null-glob qualifier, do not append another `(N)`. unquotedArgLen
	// absorbs a trailing `(…)` group, but the parser does not fold it back
	// into the loop item's value, so checkZC1040's own hasNullGlobQualifier
	// stays false and every fix pass would stack another: `pat(N)(N)(N)…`.
	if hasNullGlobQualifier(string(source[start:end])) {
		return nil
	}
	endLine, endCol := offsetLineColZC1040(source, end)
	if endLine < 0 {
		return nil
	}
	return []FixEdit{{
		Line:    endLine,
		Column:  endCol,
		Length:  0,
		Replace: "(N)",
	}}
}

func offsetLineColZC1040(source []byte, offset int) (int, int) {
	if offset < 0 || offset > len(source) {
		return -1, -1
	}
	line := 1
	col := 1
	for i := 0; i < offset; i++ {
		if source[i] == '\n' {
			line++
			col = 1
			continue
		}
		col++
	}
	return line, col
}

func checkZC1040(node ast.Node) []Violation {
	loop, ok := node.(*ast.ForLoopStatement)
	if !ok {
		return nil
	}

	// Only check "for i in items..." style loops, not arithmetic loops
	if loop.Items == nil {
		return nil
	}

	violations := []Violation{}

	for _, item := range loop.Items {
		// We are looking for string literals that look like globs (contain *, ?, etc)
		// but do NOT contain (N) or (N-...) qualifiers.

		// An array subscript (`$arr[@]`, `$arr[1]`) parses to an
		// IndexExpression. Its `[` is a subscript, not a glob char-class,
		// and it never triggers nomatch — skip it.
		if _, ok := item.(*ast.IndexExpression); ok {
			continue
		}

		val := getStringValue(item)

		// If it is quoted, it is NOT a glob expansion.
		if len(val) > 0 && (val[0] == '"' || val[0] == '\'') {
			continue
		}

		if isGlob(val) && !hasNullGlobQualifier(val) {
			violations = append(violations, Violation{
				KataID: "ZC1040",
				Message: "Glob pattern '" + val + "' may error if no files match. " +
					"Append '(N)' to enable nullglob behavior: '" + val + "(N)'",
				Line:   item.TokenLiteralNode().Line,
				Column: item.TokenLiteralNode().Column,
				Level:  SeverityStyle,
			})
		}
	}

	return violations
}

func getStringValue(node ast.Node) string {
	switch n := node.(type) {
	case *ast.StringLiteral:
		return n.Value
	case *ast.ConcatenatedExpression:
		var sb strings.Builder
		for _, p := range n.Parts {
			sb.WriteString(getStringValue(p))
		}
		return sb.String()
	case *ast.Identifier:
		return n.Value
	case *ast.GroupedExpression:
		return "(" + getStringValue(n.Expression) + ")"
	case *ast.ArrayLiteral:
		var sb strings.Builder
		sb.WriteString("(")
		for i, el := range n.Elements {
			if i > 0 {
				sb.WriteString(" ")
			}
			sb.WriteString(getStringValue(el))
		}
		sb.WriteString(")")
		return sb.String()
	default:
		// Fallback for operators treated as literals (like *)
		return n.TokenLiteral()
	}
}

func isGlob(s string) bool {
	// A `*` or `?` anywhere is a filename glob. A bare `[`/`]` is only a
	// glob char-class when it is NOT an array subscript (`$name[...]`).
	if strings.ContainsAny(s, "*?") {
		return true
	}
	if strings.ContainsAny(s, "[]") {
		return !isArraySubscriptZC1040(s)
	}
	return false
}

// isArraySubscriptZC1040 reports whether the `[` in s opens an array
// subscript (`$name[...]`, `name[...]`) rather than a glob char-class.
// A subscript bracket is preceded by a parameter/identifier name, never
// by a glob metacharacter or a path separator.
func isArraySubscriptZC1040(s string) bool {
	idx := strings.IndexByte(s, '[')
	if idx <= 0 {
		return false
	}
	prev := s[idx-1]
	return prev == '_' || prev == '}' ||
		('a' <= prev && prev <= 'z') ||
		('A' <= prev && prev <= 'Z') ||
		('0' <= prev && prev <= '9')
}

func hasNullGlobQualifier(s string) bool {
	// Zsh glob qualifiers sit in a trailing `(...)` group; nullglob is
	// the `N` flag, which may appear with others in any order: `(N)`,
	// `(@N)`, `(Nn)`, `(.N)`, `(N:t)`. Treat any qualifier group that
	// contains an `N` as nullglob-enabled.
	open := strings.LastIndexByte(s, '(')
	if open < 0 {
		return false
	}
	shut := strings.IndexByte(s[open:], ')')
	if shut < 0 {
		return false
	}
	return strings.ContainsRune(s[open:open+shut], 'N')
}

func init() {
	RegisterKata(ast.SimpleCommandNode, Kata{
		ID:    "ZC1041",
		Title: "Do not use variables in printf format string",
		Description: "Using variables in `printf` format strings allows for format string attacks and unexpected behavior " +
			"if the variable contains `%`. Use `printf '%s' \"$var\"` instead.",
		Severity: SeverityStyle,
		Check:    checkZC1041,
	})
}

func checkZC1041(node ast.Node) []Violation {
	cmd, ok := node.(*ast.SimpleCommand)
	if !ok {
		return nil
	}

	// Check if command is printf
	if cmdName, ok := cmd.Name.(*ast.Identifier); !ok || cmdName.Value != "printf" {
		return nil
	}

	if len(cmd.Arguments) == 0 {
		return nil
	}

	firstArg := cmd.Arguments[0]

	// The first argument should be a static StringLiteral.
	// If it is an Identifier ($var), ConcatenatedExpression ("$var"), or CommandSubstitution, warn.
	// Note: A StringLiteral might still contain interpolation if the lexer didn't split it,
	// but generally in this AST, StringLiteral is safe/static or single-quoted.
	// We warn if it's NOT a StringLiteral.

	_, isStringLiteral := firstArg.(*ast.StringLiteral)

	if !isStringLiteral {
		violations := []Violation{{
			KataID:  "ZC1041",
			Message: "Do not use variables in printf format string. Use `printf '..%s..' \"$var\"` instead.",
			Line:    firstArg.TokenLiteralNode().Line,
			Column:  firstArg.TokenLiteralNode().Column,
			Level:   SeverityStyle,
		}}
		return violations
	}

	// Even if it is a StringLiteral, it might be "$var" (interpolation).
	// We should inspect the value.
	if str, ok := firstArg.(*ast.StringLiteral); ok {
		val := str.Value
		// If it contains $ and is not single-quoted, it's likely a variable.
		// Heuristic: if it starts with " and contains $, it's risky.
		if len(val) > 0 && val[0] == '"' {
			// Check for $ not escaped? The lexer hands us the raw string usually.
			// Simple check: if it has unescaped $, flag it.
			// This is a basic heuristic.
			for i := 0; i < len(val); i++ {
				if val[i] == '$' && (i == 0 || val[i-1] != '\\') {
					violations := []Violation{{
						KataID:  "ZC1041",
						Message: "Do not use variables in printf format string. Use `printf '..%s..' \"$var\"` instead.",
						Line:    firstArg.TokenLiteralNode().Line,
						Column:  firstArg.TokenLiteralNode().Column,
						Level:   SeverityStyle,
					}}
					return violations
				}
			}
		}
	}

	return nil
}

func init() {
	RegisterKata(ast.ForLoopStatementNode, Kata{
		ID:    "ZC1042",
		Title: "Use \"$@\" to iterate over arguments",
		Description: "`$*` joins all arguments into a single string, which is rarely what you want in a loop. " +
			"Use `\"$@\"` to iterate over each argument individually.",
		Severity: SeverityStyle,
		Check:    checkZC1042,
	})
}

func checkZC1042(node ast.Node) []Violation {
	loop, ok := node.(*ast.ForLoopStatement)
	if !ok {
		return nil
	}

	// Only check "for i in items..." style loops
	if loop.Items == nil {
		return nil
	}

	violations := []Violation{}

	for _, item := range loop.Items {
		// Check for "$*" (quoted) or $* (unquoted)

		// Helper to get raw value structure would be useful, but let's inspect manually.
		// 1. Unquoted $* -> Identifier with Value="$*"
		// 2. Quoted "$*" -> StringLiteral (if handled by lexer as one token) or ConcatenatedExpression?

		// In our parser/lexer, variables inside quotes often result in StringLiteral if simple,
		// or if interpolated, we need to check the parts.
		// However, "$*" is special.

		found := false

		if ident, ok := item.(*ast.Identifier); ok {
			if ident.Value == "$*" {
				found = true
			}
		} else if str, ok := item.(*ast.StringLiteral); ok {
			// Check if it *contains* $* inside quotes.
			// Note: Our Lexer.readString now preserves quotes.
			// If Value is `"$"` that's bad.
			if strings.Contains(str.Value, "$*") {
				found = true
			}
		} else if concat, ok := item.(*ast.ConcatenatedExpression); ok {
			// Check parts for identifier $*
			for _, part := range concat.Parts {
				if ident, ok := part.(*ast.Identifier); ok && ident.Value == "$*" {
					found = true
					break
				}
				// Or string part containing it
				if str, ok := part.(*ast.StringLiteral); ok && strings.Contains(str.Value, "$*") {
					found = true
					break
				}
			}
		}

		if found {
			violations = append(violations, Violation{
				KataID: "ZC1042",
				Message: "Use \"$@\" instead of \"$*\" (or $*) to iterate over arguments. " +
					"\"$*\" merges arguments into a single string.",
				Line:   item.TokenLiteralNode().Line,
				Column: item.TokenLiteralNode().Column,
				Level:  SeverityStyle,
			})
		}
	}

	return violations
}

func init() {
	RegisterKata(ast.FunctionDefinitionNode, Kata{
		ID:    "ZC1043",
		Title: "Use `local` for variables in functions",
		Description: "Variables defined in functions are global by default in Zsh. " +
			"Use `local` to scope them to the function.",
		Severity: SeverityStyle,
		Check:    checkZC1043,
		Fix:      fixZC1043,
	})
}

// fixZC1043 prepends `local ` to the unscoped assignment the detector
// flagged. The violation's Line/Column points at the assignment LHS;
// inserting `local ` there yields `local NAME=value`. On re-run the
// detector recognises `local …` as a declaration and skips the line,
// so the rewrite is idempotent.
func fixZC1043(_ ast.Node, v Violation, source []byte) []FixEdit {
	off := LineColToByteOffset(source, v.Line, v.Column)
	if off < 0 || off >= len(source) {
		return nil
	}
	// Defensive idempotency guard: refuse to insert if a declaration
	// keyword already sits at the violation column.
	for _, prefix := range []string{"local ", "typeset ", "declare ", "integer ", "float ", "readonly "} {
		end := off + len(prefix)
		if end <= len(source) && string(source[off:end]) == prefix {
			return nil
		}
	}
	return []FixEdit{{
		Line:    v.Line,
		Column:  v.Column,
		Length:  0,
		Replace: "local ",
	}}
}

var zc1043LocalDecls = map[string]struct{}{
	"local": {}, "typeset": {}, "declare": {},
	"integer": {}, "float": {}, "readonly": {},
}

func checkZC1043(node ast.Node) []Violation {
	funcDef, ok := node.(*ast.FunctionDefinition)
	if !ok {
		return nil
	}
	violations := []Violation{}
	locals := make(map[string]bool)
	ast.Walk(funcDef.Body, func(n ast.Node) bool {
		if _, ok := n.(*ast.FunctionDefinition); ok && n != funcDef {
			return false
		}
		zc1043HarvestLocals(n, locals)
		if v, ok := zc1043UnscopedAssign(n, locals); ok {
			violations = append(violations, v)
		}
		return true
	})
	return violations
}

func zc1043HarvestLocals(n ast.Node, locals map[string]bool) {
	// `local -a x`, `typeset -A m`, `declare -i n` — a flagged declaration
	// parses as a DeclarationStatement, not a command, so its names must be
	// harvested here too or a later assignment to the already-local
	// variable is wrongly flagged.
	if decl, ok := n.(*ast.DeclarationStatement); ok {
		for _, assign := range decl.Assignments {
			if assign.Name != nil {
				locals[assign.Name.String()] = true
			}
		}
		return
	}
	cmd, ok := n.(*ast.SimpleCommand)
	if !ok {
		return
	}
	if _, hit := zc1043LocalDecls[cmd.Name.String()]; !hit {
		return
	}
	for _, arg := range cmd.Arguments {
		argStr := arg.String()
		if argStr == "" || argStr[0] == '-' {
			continue
		}
		name := argStr
		for i, c := range argStr {
			if c == '=' {
				name = argStr[:i]
				break
			}
		}
		locals[name] = true
	}
}

// zc1043ReturnParams are the Zsh special parameters used by convention
// to return values from a function to its caller (`man zshparam`,
// `man zshmisc` =~). Assigning them inside a function is intentionally
// global, so `local` would break the return; ZC1043 must not flag them.
var zc1043ReturnParams = map[string]bool{
	"REPLY": true, "reply": true,
	"MATCH": true, "MBEGIN": true, "MEND": true,
	"match": true, "mbegin": true, "mend": true,
	"psvar": true,
}

// zc1043SpecialGlobals are Zsh special parameters that are global by
// design: assigning them inside a function without `local` is the
// intended idiom, and `local` would break it. ZLE widget functions write
// editor state (`man zshzle` Special Parameters) — `local -h BUFFER`
// severs the editor binding and the edit is lost. Prompt-setup functions
// write the prompt strings (`man zshparam`, `man zshcontrib` promptinit)
// — `local PROMPT` discards the prompt on return. ZC1043 must not flag
// these; suggesting `local` for them is wrong advice.
var zc1043SpecialGlobals = map[string]bool{
	// ZLE editor state (writable inside widgets).
	"BUFFER": true, "LBUFFER": true, "RBUFFER": true,
	"CURSOR": true, "MARK": true, "CUTBUFFER": true,
	"HISTNO": true, "LASTABORTEDSEARCH": true, "NUMERIC": true,
	"PREDISPLAY": true, "POSTDISPLAY": true, "REGION_ACTIVE": true,
	"region_highlight": true, "killring": true, "registers": true,
	"UNDO_LIMIT_NO": true, "YANK_START": true, "YANK_END": true,
	"ZLE_STATE": true,
	// Prompt strings (set globally in precmd / prompt_<theme>_setup).
	"PROMPT": true, "PROMPT2": true, "PROMPT3": true, "PROMPT4": true,
	"RPROMPT": true, "RPROMPT2": true, "SPROMPT": true,
	"PS1": true, "PS2": true, "PS3": true, "PS4": true,
	"RPS1": true, "RPS2": true, "prompt_opts": true,
	// Special tied and shell-state parameters. path/PATH (and the other
	// *path pairs) are tied; fpath, cdpath, options, dirstack and the
	// alias/function hashes are global by nature. Assigning them inside a
	// function mutates the shell-wide value on purpose — `local fpath`
	// scopes it away and silently breaks plugin load/unload. ZC1043 must
	// not suggest `local` for them.
	"path": true, "PATH": true, "fpath": true, "FPATH": true,
	"cdpath": true, "CDPATH": true, "manpath": true, "MANPATH": true,
	"mailpath": true, "MAILPATH": true, "infopath": true, "INFOPATH": true,
	"module_path": true, "MODULE_PATH": true,
	"psvar": true, "watch": true, "fignore": true,
	"options": true, "commands": true, "functions": true,
	"dis_functions": true, "aliases": true, "galiases": true,
	"saliases": true, "dis_aliases": true, "parameters": true,
	"modules": true, "dirstack": true, "nameddirs": true,
	"userdirs": true,
}

func zc1043UnscopedAssign(n ast.Node, locals map[string]bool) (Violation, bool) {
	exprStmt, ok := n.(*ast.ExpressionStatement)
	if !ok {
		return Violation{}, false
	}
	// A Zsh inline env-var prefix (`DEBUG=true echo foo`) scopes the
	// assignment to the following command — it is not a persistent
	// global, so it must not be flagged.
	if exprStmt.EnvPrefix {
		return Violation{}, false
	}
	assign, ok := exprStmt.Expression.(*ast.InfixExpression)
	if !ok || assign.Operator != "=" {
		return Violation{}, false
	}
	ident, ok := assign.Left.(*ast.Identifier)
	if !ok || locals[ident.Value] ||
		zc1043ReturnParams[ident.Value] || zc1043SpecialGlobals[ident.Value] {
		return Violation{}, false
	}
	rhs := ""
	if assign.Right != nil {
		rhs = assign.Right.String()
	}
	return Violation{
		KataID: "ZC1043",
		Message: "Variable '" + ident.Value + "' is assigned without 'local'. It will be global. " +
			"Use `local " + ident.Value + "=" + rhs + "`.",
		Line:   ident.Token.Line,
		Column: ident.Token.Column,
		Level:  SeverityStyle,
	}, true
}

func init() {
	RegisterKata(ast.ProgramNode, Kata{
		ID:    "ZC1044",
		Title: "Check for unchecked `cd` commands",
		Description: "`cd` failures should be handled to avoid executing commands in the wrong directory. " +
			"Use `cd ... || return` (or `exit`).",
		Severity: SeverityWarning,
		Check:    checkZC1044,
	})
}

func checkZC1044(node ast.Node) []Violation {
	// We only run on ProgramNode, but we do a full context-aware traversal.
	// Since main.go calls Check on every node, we might get called for Program.
	// But we might also want to ensure we don't double check if we traverse children.
	// Actually, if we register ONLY for ProgramNode, we are called once per file.
	// BUT, standard ast.Walk visits all nodes and calls Check.
	// If Check returns violations, they are added.
	// So if we implement a full walker here, it works.

	violations := []Violation{}

	walkZC1044(node, false, &violations)

	return violations
}

func walkZC1044(node ast.Node, isChecked bool, violations *[]Violation) {
	if node == nil {
		return
	}
	if v := reflect.ValueOf(node); v.Kind() == reflect.Pointer && v.IsNil() {
		return
	}
	if walkZC1044Compound(node, isChecked, violations) {
		return
	}
	walkZC1044Leaf(node, isChecked, violations)
}

// walkZC1044Compound covers the block-shaped node types and reports
// whether it consumed the node. Splitting the dispatch keeps each
// helper under the gocyclo > 15 floor.
func walkZC1044Compound(node ast.Node, isChecked bool, violations *[]Violation) bool {
	switch n := node.(type) {
	case *ast.Program:
		walkZC1044StatementSlice(n.Statements, false, violations)
	case *ast.BlockStatement:
		walkZC1044Block(n.Statements, isChecked, violations)
	case *ast.GroupedExpression:
		walkZC1044(n.Expression, isChecked, violations)
	case *ast.IfStatement:
		walkZC1044(n.Condition, true, violations)
		walkZC1044(n.Consequence, isChecked, violations)
		walkZC1044(n.Alternative, isChecked, violations)
	case *ast.WhileLoopStatement:
		walkZC1044(n.Condition, true, violations)
		walkZC1044(n.Body, false, violations)
	case *ast.ForLoopStatement:
		walkZC1044ForLoop(n, violations)
	case *ast.FunctionDefinition:
		walkZC1044(n.Body, true, violations)
	case *ast.FunctionLiteral:
		// `function name { … }` builds a FunctionLiteral while `name() { … }`
		// builds a FunctionDefinition. The two forms are identical in Zsh, so
		// a `cd` inside either changes the caller's directory the same way.
		walkZC1044(n.Body, true, violations)
	case *ast.CaseStatement:
		walkZC1044CaseClauses(n, isChecked, violations)
	case *ast.SelectStatement:
		walkZC1044(n.Body, false, violations)
	default:
		return false
	}
	return true
}

// walkZC1044CaseClauses descends into a case statement's clause bodies. A
// clause body runs in the current shell, so a `cd` there has the same
// blast radius as one at the top level; only the subject expression is
// skipped, since it cannot hold a command whose failure matters here.
func walkZC1044CaseClauses(n *ast.CaseStatement, isChecked bool, violations *[]Violation) {
	for _, clause := range n.Clauses {
		if clause == nil {
			continue
		}
		walkZC1044(clause.Body, isChecked, violations)
	}
}

func walkZC1044Leaf(node ast.Node, isChecked bool, violations *[]Violation) {
	switch n := node.(type) {
	case *ast.ExpressionStatement:
		walkZC1044(n.Expression, isChecked, violations)
	case *ast.InfixExpression:
		walkZC1044Infix(n, isChecked, violations)
	case *ast.PrefixExpression:
		walkZC1044(n.Right, n.Operator == "!" || (n.Operator == "" && isChecked), violations)
	case *ast.SimpleCommand:
		checkCommandZC1044(n, isChecked, violations)
		for _, arg := range n.Arguments {
			walkZC1044(arg, false, violations)
		}
	case *ast.CommandSubstitution:
		walkZC1044(n.Command, false, violations)
	}
}

func walkZC1044StatementSlice(stmts []ast.Statement, isChecked bool, violations *[]Violation) {
	for _, stmt := range stmts {
		walkZC1044(stmt, isChecked, violations)
	}
}

func walkZC1044Block(stmts []ast.Statement, isChecked bool, violations *[]Violation) {
	for i, stmt := range stmts {
		check := isChecked && i == len(stmts)-1
		walkZC1044(stmt, check, violations)
	}
}

func walkZC1044ForLoop(n *ast.ForLoopStatement, violations *[]Violation) {
	walkZC1044(n.Init, false, violations)
	walkZC1044(n.Condition, true, violations)
	walkZC1044(n.Post, false, violations)
	for _, item := range n.Items {
		walkZC1044(item, false, violations)
	}
	walkZC1044(n.Body, false, violations)
}

func walkZC1044Infix(n *ast.InfixExpression, isChecked bool, violations *[]Violation) {
	switch n.Operator {
	case "||":
		walkZC1044(n.Left, true, violations)
		walkZC1044(n.Right, isChecked, violations)
	case "&&":
		walkZC1044(n.Left, isChecked, violations)
		walkZC1044(n.Right, isChecked, violations)
	default:
		walkZC1044(n.Left, false, violations)
		walkZC1044(n.Right, false, violations)
	}
}

func checkCommandZC1044(cmd *ast.SimpleCommand, isChecked bool, violations *[]Violation) {
	if isChecked {
		return
	}
	name, ok := cmd.Name.(*ast.Identifier)
	if !ok || name.Value != "cd" {
		return
	}
	// An assignment to a variable named `cd` (`cd=${cd/…}`) is parsed as a
	// `cd` command whose first argument is the `=value` tail when it sits on
	// the right of `&&`/`||`. The cd builtin never takes an argument that
	// begins with `=`, so this shape is the assignment, not a directory
	// change — skip it.
	if len(cmd.Arguments) > 0 && strings.HasPrefix(cmd.Arguments[0].String(), "=") {
		return
	}
	*violations = append(*violations, Violation{
		KataID:  "ZC1044",
		Message: "Use `cd ... || return` (or `exit`) in case cd fails.",
		Line:    name.Token.Line,
		Column:  name.Token.Column,
		Level:   SeverityWarning,
	})
}

func init() {
	kata := Kata{
		ID:    "ZC1045",
		Title: "Declare and assign separately to avoid masking return values",
		Description: "Declaring a variable with `local var=$(cmd)` masks the return value of `cmd`. " +
			"The `local` command returns 0 (success) even if `cmd` fails. " +
			"Declare the variable first (`local var`), then assign it (`var=$(cmd)`).",
		Severity: SeverityInfo,
		Check:    checkZC1045,
	}
	RegisterKata(ast.SimpleCommandNode, kata)
	RegisterKata(ast.DeclarationStatementNode, kata)
}

func checkZC1045(node ast.Node) []Violation {
	violations := []Violation{}

	// Check SimpleCommand (local, readonly)
	if cmd, ok := node.(*ast.SimpleCommand); ok {
		name := cmd.Name.String()
		if name == "local" || name == "readonly" {
			for _, arg := range cmd.Arguments {
				if hasCommandSubstitutionAssignment(arg) {
					violations = append(violations, Violation{
						KataID: "ZC1045",
						Message: "Declare and assign separately to avoid masking return values. " +
							"`" + name + " var=$(cmd)` masks the exit code of `cmd`.",
						Line:   arg.TokenLiteralNode().Line,
						Column: arg.TokenLiteralNode().Column,
						Level:  SeverityInfo,
					})
				}
			}
		}
	}

	// Check DeclarationStatement (typeset, declare)
	if decl, ok := node.(*ast.DeclarationStatement); ok {
		// Command is "typeset" or "declare"
		for _, assign := range decl.Assignments {
			if assign.Value != nil && isCommandSubstitution(assign.Value) {
				violations = append(violations, Violation{
					KataID: "ZC1045",
					Message: "Declare and assign separately to avoid masking return values. " +
						"`" + decl.Command + " var=$(cmd)` masks the exit code of `cmd`.",
					Line:   decl.Token.Line,
					Column: decl.Token.Column,
					Level:  SeverityInfo,
				})
			}
		}
	}

	return violations
}

func hasCommandSubstitutionAssignment(arg ast.Expression) bool {
	// Argument structure depends on parsing.
	// Usually ConcatenatedExpression for `var=$(cmd)`: [Identifier(var), StringLiteral(=), DollarParenExpression]
	// Or `var=`cmd``: [Identifier(var), StringLiteral(=), CommandSubstitution]

	concat, ok := arg.(*ast.ConcatenatedExpression)
	if !ok {
		return false
	}

	hasEquals := false
	hasCmdSubst := false

	for _, part := range concat.Parts {
		if str, ok := part.(*ast.StringLiteral); ok && str.Value == "=" {
			hasEquals = true
			continue
		}

		if hasEquals {
			// Check if RHS has command substitution
			if isCommandSubstitution(part) {
				hasCmdSubst = true
			}
		}
	}

	return hasEquals && hasCmdSubst
}

func isCommandSubstitution(node ast.Node) bool {
	switch n := node.(type) {
	case *ast.CommandSubstitution:
		return true
	case *ast.DollarParenExpression:
		// `$(( … ))` arithmetic expansion runs no command, so it masks
		// no exit code — only `$(cmd)` does. Both parse to a
		// DollarParenExpression; the arithmetic form is excluded.
		return !isArithmeticExpansion(n)
	case *ast.ConcatenatedExpression:
		return zc1045ConcatHasSub(n)
	case *ast.StringLiteral:
		return zc1045StringHasSub(n.Value)
	}
	return false
}

// isArithmeticExpansion reports whether a DollarParenExpression is a
// `$(( … ))` arithmetic expansion rather than a `$(cmd)` command
// substitution. An arithmetic operand is a bare number / name, or an
// InfixExpression joined by an arithmetic operator; a command
// substitution wraps a command (a SimpleCommand, a pipeline `|`, or a
// logical chain `&&` / `||`).
func isArithmeticExpansion(dp *ast.DollarParenExpression) bool {
	switch c := dp.Command.(type) {
	case *ast.Identifier, *ast.IntegerLiteral:
		return true
	case *ast.InfixExpression:
		// A pipeline `|` or logical chain `&&` / `||` is a command;
		// `$(sleep 1 &)` parses its `&` as a SimpleCommand, so a bare
		// infix `&` here is only ever bitwise-AND arithmetic.
		switch c.Operator {
		case "|", "||", "&&":
			return false
		}
		return true
	}
	return false
}

func zc1045ConcatHasSub(n *ast.ConcatenatedExpression) bool {
	for _, p := range n.Parts {
		if isCommandSubstitution(p) {
			return true
		}
	}
	return false
}

// zc1045StringHasSub scans a double-quoted string literal for embedded
// `$(...)` or backtick command substitutions, ignoring backslash-
// escaped bytes.
func zc1045StringHasSub(val string) bool {
	if len(val) < 2 || val[0] != '"' || val[len(val)-1] != '"' {
		return false
	}
	for i := 0; i < len(val); i++ {
		switch val[i] {
		case '\\':
			i++
		case '`':
			return true
		case '$':
			if i+1 < len(val) && val[i+1] == '(' {
				return true
			}
		}
	}
	return false
}

func init() {
	RegisterKata(ast.SimpleCommandNode, Kata{
		ID:    "ZC1046",
		Title: "Avoid `eval`",
		Description: "`eval` is dangerous as it executes arbitrary code. " +
			"Use arrays, parameter expansion, or other constructs instead.",
		Severity: SeverityWarning,
		Check:    checkZC1046,
	})
}

func checkZC1046(node ast.Node) []Violation {
	cmd, ok := node.(*ast.SimpleCommand)
	if !ok {
		return nil
	}

	name := cmd.Name.String()

	// Check for direct 'eval'
	if name == "eval" {
		return []Violation{{
			KataID:  "ZC1046",
			Message: "Avoid `eval`. It allows execution of arbitrary code and is hard to debug.",
			Line:    cmd.Token.Line,
			Column:  cmd.Token.Column,
			Level:   SeverityWarning,
		}}
	}

	// Check for 'builtin eval' or 'command eval'
	if (name == "builtin" || name == "command") && len(cmd.Arguments) > 0 {
		arg := cmd.Arguments[0]
		if arg.String() == "eval" {
			return []Violation{{
				KataID:  "ZC1046",
				Message: "Avoid `eval`. It allows execution of arbitrary code and is hard to debug.",
				Line:    arg.TokenLiteralNode().Line,
				Column:  arg.TokenLiteralNode().Column,
				Level:   SeverityWarning,
			}}
		}
	}

	return nil
}

func init() {
	RegisterKata(ast.SimpleCommandNode, Kata{
		ID:    "ZC1047",
		Title: "Avoid `sudo` in scripts",
		Description: "Using `sudo` in scripts is generally discouraged. It makes the script interactive and less portable. " +
			"Run the script as root or use `sudo` to invoke the script.",
		Severity: SeverityWarning,
		Check:    checkZC1047,
	})
}

func checkZC1047(node ast.Node) []Violation {
	cmd, ok := node.(*ast.SimpleCommand)
	if !ok {
		return nil
	}

	// Check if command is sudo
	if name, ok := cmd.Name.(*ast.Identifier); ok && name.Value == "sudo" {
		return []Violation{{
			KataID:  "ZC1047",
			Message: "Avoid `sudo` in scripts. Run the entire script as root if privileges are required.",
			Line:    name.Token.Line,
			Column:  name.Token.Column,
			Level:   SeverityWarning,
		}}
	}

	return nil
}

func init() {
	RegisterKata(ast.SimpleCommandNode, Kata{
		ID:    "ZC1048",
		Title: "Avoid `source` with relative paths",
		Description: "Sourcing a file with a relative path (e.g. `source ./lib.zsh`) depends on the current " +
			"working directory. Use `${0:a:h}/lib.zsh` to source relative to the script location.",
		Severity: SeverityStyle,
		Check:    checkZC1048,
	})
}

func checkZC1048(node ast.Node) []Violation {
	cmd, ok := node.(*ast.SimpleCommand)
	if !ok {
		return nil
	}

	// Check if command is source or .
	name := cmd.Name.String()
	if name != "source" && name != "." {
		return nil
	}

	if len(cmd.Arguments) == 0 {
		return nil
	}

	arg := cmd.Arguments[0]

	// Check if arg is a StringLiteral or ConcatenatedExpression starting with "./" or "../"
	val := getStringValue(arg)

	// Remove quoting for check manually to avoid tool call escaping issues
	if len(val) > 0 && (val[0] == '"' || val[0] == '\'') {
		val = val[1:]
	}
	if len(val) > 0 && (val[len(val)-1] == '"' || val[len(val)-1] == '\'') {
		val = val[:len(val)-1]
	}

	if strings.HasPrefix(val, "./") || strings.HasPrefix(val, "../") {
		return []Violation{{
			KataID:  "ZC1048",
			Message: "Avoid `source` with relative paths. Use `${0:a:h}/...` to resolve relative to the script.",
			Line:    arg.TokenLiteralNode().Line,
			Column:  arg.TokenLiteralNode().Column,
			Level:   SeverityStyle,
		}}
	}

	return nil
}

func init() {
	RegisterKata(ast.SimpleCommandNode, Kata{
		ID:    "ZC1049",
		Title: "Prefer functions over aliases",
		Description: "Aliases are expanded at parse time and can be confusing in scripts. " +
			"Use functions for more predictable behavior.",
		Severity: SeverityStyle,
		Check:    checkZC1049,
	})
}

func checkZC1049(node ast.Node) []Violation {
	cmd, ok := node.(*ast.SimpleCommand)
	if !ok {
		return nil
	}

	// Check if command is alias
	if name, ok := cmd.Name.(*ast.Identifier); ok && name.Value == "alias" {
		// Global (`alias -g`) and suffix (`alias -s`) aliases have no
		// function equivalent — a global alias expands outside command
		// position, a suffix alias triggers on a file extension — so
		// "prefer a function" is impossible advice. Skip them.
		if zc1049HasGlobalOrSuffixFlag(cmd) {
			return nil
		}
		// Only an alias definition (`alias name=value`) can be replaced by
		// a function. The listing and query forms (`alias`, `alias -L`,
		// `alias name`, `alias | …`) have no `name=value` argument and just
		// print existing aliases, so "prefer a function" is impossible
		// advice. Skip them.
		if !zc1049HasDefinition(cmd) {
			return nil
		}
		return []Violation{{
			KataID: "ZC1049",
			Message: "Prefer functions over aliases. " +
				"Aliases are expanded at parse time and can behave unexpectedly in scripts.",
			Line:   name.Token.Line,
			Column: name.Token.Column,
			Level:  SeverityStyle,
		}}
	}

	return nil
}

// zc1049HasDefinition reports whether the alias command actually defines
// an alias — an argument of the form `name=value`. Without one the
// command lists or queries existing aliases, which no function replaces.
func zc1049HasDefinition(cmd *ast.SimpleCommand) bool {
	for _, arg := range cmd.Arguments {
		// A definition word carries `=` with a non-empty name in front.
		// Flags (`-L`, `-m`, the already-handled `-g`/`-s`) never carry
		// `=`, so an `=` past the first byte means a real definition. Use
		// the node's full text rather than reassembling parts, so a name
		// built from a parameter expansion (`alias ${CMD}=val`) or an
		// unusual dashed name (`alias -- -='cd -'`) is still recognised.
		if eq := strings.IndexByte(arg.String(), '='); eq > 0 {
			return true
		}
	}
	return false
}

// zc1049HasGlobalOrSuffixFlag reports whether an alias command carries
// the `-g` (global) or `-s` (suffix) flag.
func zc1049HasGlobalOrSuffixFlag(cmd *ast.SimpleCommand) bool {
	for _, arg := range cmd.Arguments {
		// A flag such as `-g` lexes as `-` + `g`, so it arrives as a
		// ConcatenatedExpression rather than a single Identifier;
		// reassemble the word before inspecting it.
		v := zc1049ArgText(arg)
		// A short-flag word (`-g`, `-s`, `-gs`, ...): leading `-`, not
		// `--`, not a `name=value` assignment word.
		if len(v) >= 2 && v[0] == '-' && v[1] != '-' && strings.ContainsAny(v, "gs") {
			return true
		}
	}
	return false
}

// zc1049ArgText reassembles the literal text of a command argument from
// its Identifier and StringLiteral parts.
func zc1049ArgText(arg ast.Expression) string {
	switch a := arg.(type) {
	case *ast.Identifier:
		return a.Value
	case *ast.ConcatenatedExpression:
		var b strings.Builder
		for _, part := range a.Parts {
			switch p := part.(type) {
			case *ast.Identifier:
				b.WriteString(p.Value)
			case *ast.StringLiteral:
				b.WriteString(p.Value)
			}
		}
		return b.String()
	}
	return ""
}

func init() {
	RegisterKata(ast.ForLoopStatementNode, Kata{
		ID:    "ZC1050",
		Title: "Avoid iterating over `ls` output",
		Description: "Iterating over `ls` output is fragile because filenames can contain spaces and newlines. " +
			"Use globs (e.g. `for f in *.txt`) instead.",
		Severity: SeverityStyle,
		Check:    checkZC1050,
	})
}

func checkZC1050(node ast.Node) []Violation {
	loop, ok := node.(*ast.ForLoopStatement)
	if !ok {
		return nil
	}

	// Check loop items
	if loop.Items == nil {
		return nil
	}

	violations := []Violation{}

	for _, item := range loop.Items {
		// Check for $(ls ...) or `ls ...`
		cmd := getCommandFromSubstitution(item)
		if cmd != nil {
			if simpleCmd, ok := cmd.(*ast.SimpleCommand); ok {
				if name, ok := simpleCmd.Name.(*ast.Identifier); ok && name.Value == "ls" {
					violations = append(violations, Violation{
						KataID: "ZC1050",
						Message: "Avoid iterating over `ls` output. " +
							"Use globs (e.g. `*.txt`) to handle filenames with spaces correctly.",
						Line:   item.TokenLiteralNode().Line,
						Column: item.TokenLiteralNode().Column,
						Level:  SeverityStyle,
					})
				}
			}
		}
	}

	return violations
}

func getCommandFromSubstitution(node ast.Node) ast.Node {
	switch n := node.(type) {
	case *ast.CommandSubstitution:
		return n.Command
	case *ast.DollarParenExpression:
		return n.Command
	case *ast.ConcatenatedExpression:
		// Check if any part is a substitution of ls
		for _, part := range n.Parts {
			if cmd := getCommandFromSubstitution(part); cmd != nil {
				return cmd
			}
		}
	}
	return nil
}

func init() {
	RegisterKata(ast.SimpleCommandNode, Kata{
		ID:    "ZC1051",
		Title: "Guard variables in `rm` against empty values",
		Description: "An unquoted expansion in `rm` is dangerous when its value is empty " +
			"or unset: `rm $file` becomes bare `rm`, and `rm -rf $dir/` becomes " +
			"`rm -rf /`. Quoting alone does not fix the trailing-slash case — guard " +
			"with `${dir:?}` or `[[ -n $dir ]]`. In default Zsh an unquoted `$var` " +
			"does not word-split or glob (those are Bash / `emulate sh` behaviors), " +
			"but unquoted command substitution `$(...)` does split.",
		Severity: SeverityWarning,
		Check:    checkZC1051,
		Fix:      fixZC1051,
	})
}

// fixZC1051 wraps an unquoted `$VAR` argument in double-quotes.
// Two edits: one `"` before the arg and one after. Arg span is
// measured from source — we scan forward from the arg's token
// position until the first unescaped whitespace / delimiter,
// honouring `{…}` / `[…]` / `(…)` nesting so expansions like
// `${var[1]}`, `$(cmd)`, `${arr[@]}` stay whole.
func fixZC1051(_ ast.Node, v Violation, source []byte) []FixEdit {
	start := LineColToByteOffset(source, v.Line, v.Column)
	if start < 0 || start >= len(source) {
		return nil
	}
	argLen := unquotedArgLen(source, start)
	if argLen == 0 {
		return nil
	}
	endLine, endCol := offsetLineColZC1051(source, start+argLen)
	if endLine < 0 {
		return nil
	}
	return []FixEdit{
		{Line: v.Line, Column: v.Column, Length: 0, Replace: `"`},
		{Line: endLine, Column: endCol, Length: 0, Replace: `"`},
	}
}

// unquotedArgLen returns the byte length of a shell-word starting
// at offset. Honours brace / paren / bracket nesting so
// `${arr[$i]}` and `$(cmd (sub))` stay whole, and stops on the
// first top-level delimiter.
func unquotedArgLen(source []byte, offset int) int {
	if offset < 0 || offset >= len(source) {
		return 0
	}
	st := unquotedArgScan{}
	for n := 0; offset+n < len(source); n++ {
		c := source[offset+n]
		if st.atTopLevel() && unquotedArgIsTerminator(c) {
			return n
		}
		st.advance(c)
	}
	return len(source) - offset
}

type unquotedArgScan struct {
	braceDepth, parenDepth, bracketDepth int
}

func (s *unquotedArgScan) atTopLevel() bool {
	return s.braceDepth == 0 && s.parenDepth == 0 && s.bracketDepth == 0
}

func (s *unquotedArgScan) advance(c byte) {
	switch c {
	case '{':
		s.braceDepth++
	case '}':
		if s.braceDepth > 0 {
			s.braceDepth--
		}
	case '(':
		s.parenDepth++
	case ')':
		if s.parenDepth > 0 {
			s.parenDepth--
		}
	case '[':
		s.bracketDepth++
	case ']':
		if s.bracketDepth > 0 {
			s.bracketDepth--
		}
	}
}

func unquotedArgIsTerminator(c byte) bool {
	switch c {
	case ' ', '\t', '\n', ';', '|', '&', '>', '<', ')':
		return true
	}
	return false
}

func offsetLineColZC1051(source []byte, offset int) (int, int) {
	if offset < 0 || offset > len(source) {
		return -1, -1
	}
	line := 1
	col := 1
	for i := 0; i < offset; i++ {
		if source[i] == '\n' {
			line++
			col = 1
			continue
		}
		col++
	}
	return line, col
}

// Splitting can remove a whitespace-only path after :? accepts its value.
func rmHasEffectiveGuard(param *ast.ArrayAccess) bool {
	return param.Guarded && !param.Split && !zc1075HasSplitFlag(param.Flags)
}

func checkZC1051(node ast.Node) []Violation {
	cmd, ok := node.(*ast.SimpleCommand)
	if !ok {
		return nil
	}

	// Check if command is rm
	if name, ok := cmd.Name.(*ast.Identifier); !ok || name.Value != "rm" {
		return nil
	}

	violations := []Violation{}

	for _, arg := range cmd.Arguments {
		isUnquoted := false

		switch n := arg.(type) {
		case *ast.Identifier:
			// $VAR
			if len(n.Value) > 0 && n.Value[0] == '$' {
				isUnquoted = true
			}
		case *ast.PrefixExpression:
			// $var (if parsed as prefix)
			if n.Operator == "$" {
				isUnquoted = true
			}
		case *ast.ArrayAccess:
			// ${var[...]} unquoted: an empty element is elided, changing
			// what rm targets. Default Zsh does not split or glob the
			// expansion; the hazard is the empty/unset value, not globbing.
			isUnquoted = !rmHasEffectiveGuard(n)
		case *ast.DollarParenExpression:
			// $(...)
			isUnquoted = true
		}

		if isUnquoted {
			violations = append(violations, Violation{
				KataID:  "ZC1051",
				Message: "Unquoted expansion in `rm`. An empty value changes the target — `rm -rf $dir/` becomes `rm -rf /`. Guard with `${dir:?}`.",
				Line:    arg.TokenLiteralNode().Line,
				Column:  arg.TokenLiteralNode().Column,
				Level:   SeverityWarning,
			})
		}
	}

	return violations
}

func init() {
	RegisterKata(ast.SimpleCommandNode, Kata{
		ID:    "ZC1052",
		Title: "Avoid `sed -i` for portability",
		Description: "`sed -i` usage varies between GNU/Linux and macOS/BSD. " +
			"macOS requires an extension argument (e.g. `sed -i ''`), while GNU does not. " +
			"Use a temporary file and `mv`, or `perl -i`, for portability.",
		Severity: SeverityStyle,
		Check:    checkZC1052,
	})
}

func checkZC1052(node ast.Node) []Violation {
	cmd, ok := node.(*ast.SimpleCommand)
	if !ok {
		return nil
	}

	if name, ok := cmd.Name.(*ast.Identifier); !ok || name.Value != "sed" {
		return nil
	}

	violations := []Violation{}

	for _, arg := range cmd.Arguments {
		argStr := arg.String()
		argStr = strings.Trim(argStr, "\"'")
		if strings.HasPrefix(argStr, "-") {
			if argStr == "-i" {
				violations = append(violations, Violation{
					KataID:  "ZC1052",
					Message: "`sed -i` is non-portable (GNU vs BSD differences). Use `perl -i` or a temporary file.",
					Line:    arg.TokenLiteralNode().Line,
					Column:  arg.TokenLiteralNode().Column,
					Level:   SeverityStyle,
				})
			}
		}
	}

	return violations
}

func init() {
	RegisterKata(ast.IfStatementNode, Kata{
		ID:    "ZC1053",
		Title: "Silence `grep` output in conditions",
		Description: "Using `grep` in a condition prints matches to stdout. " +
			"Use `grep -q` (or `> /dev/null`) to silence output if you only care about the exit code.",
		Severity: SeverityStyle,
		Check:    checkZC1053,
		Fix:      fixZC1053,
	})
	RegisterKata(ast.WhileLoopStatementNode, Kata{
		ID:    "ZC1053",
		Title: "Silence `grep` output in conditions",
		Description: "Using `grep` in a condition prints matches to stdout. " +
			"Use `grep -q` (or `> /dev/null`) to silence output if you only care about the exit code.",
		Severity: SeverityStyle,
		Check:    checkZC1053,
		Fix:      fixZC1053,
	})
}

// fixZC1053 inserts ` -q` directly after the grep / egrep / fgrep /
// zgrep command name reported at the violation column. Idempotent —
// once `-q` is present the detector's hasQuiet check short-circuits
// and the kata no longer fires. Defensive byte-match guard refuses
// to insert unless the source at the offset is one of the recognised
// grep variants followed by whitespace.
func fixZC1053(_ ast.Node, v Violation, source []byte) []FixEdit {
	off := LineColToByteOffset(source, v.Line, v.Column)
	if off < 0 {
		return nil
	}
	var name string
	for _, n := range []string{"grep", "egrep", "fgrep", "zgrep"} {
		end := off + len(n)
		if end > len(source) {
			continue
		}
		if string(source[off:end]) != n {
			continue
		}
		// Boundary: next byte must be whitespace, newline, or end of file.
		if end < len(source) {
			c := source[end]
			if c != ' ' && c != '\t' && c != '\n' {
				continue
			}
		}
		name = n
		break
	}
	if name == "" {
		return nil
	}
	insertAt := off + len(name)
	line, col := offsetLineColZC1053(source, insertAt)
	if line < 0 {
		return nil
	}
	return []FixEdit{{
		Line:    line,
		Column:  col,
		Length:  0,
		Replace: " -q",
	}}
}

func offsetLineColZC1053(source []byte, offset int) (int, int) {
	if offset < 0 || offset > len(source) {
		return -1, -1
	}
	line := 1
	col := 1
	for i := 0; i < offset; i++ {
		if source[i] == '\n' {
			line++
			col = 1
			continue
		}
		col++
	}
	return line, col
}

func checkZC1053(node ast.Node) []Violation {
	violations := []Violation{}

	var condition ast.Node

	switch n := node.(type) {
	case *ast.IfStatement:
		condition = n.Condition
	case *ast.WhileLoopStatement:
		condition = n.Condition
	default:
		return nil
	}

	if condition == nil {
		return nil
	}

	walkZC1053(condition, false, &violations)

	return violations
}

func walkZC1053(node ast.Node, isSilenced bool, violations *[]Violation) {
	if node == nil {
		return
	}
	// Guard typed-nil interface values: a switch arm would otherwise
	// receive a nil receiver and panic on the first field access.
	if v := reflect.ValueOf(node); v.Kind() == reflect.Pointer && v.IsNil() {
		return
	}
	switch n := node.(type) {
	case *ast.BlockStatement:
		for _, stmt := range n.Statements {
			walkZC1053(stmt, isSilenced, violations)
		}
	case *ast.ExpressionStatement:
		walkZC1053(n.Expression, isSilenced, violations)
	case *ast.InfixExpression:
		zc1053WalkInfix(n, isSilenced, violations)
	case *ast.PrefixExpression:
		if n.Operator == "!" {
			walkZC1053(n.Right, isSilenced, violations)
		}
	case *ast.Redirection:
		walkZC1053(n.Left, isSilenced || zc1053SilencesStdout(n), violations)
	case *ast.SimpleCommand:
		checkCommandZC1053(n, isSilenced, violations)
	case *ast.GroupedExpression:
		walkZC1053(n.Expression, isSilenced, violations)
	}
}

func zc1053WalkInfix(n *ast.InfixExpression, isSilenced bool, violations *[]Violation) {
	if n.Operator == "|" {
		// Left side of pipe is silenced (stdout goes to pipe).
		walkZC1053(n.Left, true, violations)
		walkZC1053(n.Right, isSilenced, violations)
		return
	}
	walkZC1053(n.Left, isSilenced, violations)
	walkZC1053(n.Right, isSilenced, violations)
}

func zc1053SilencesStdout(n *ast.Redirection) bool {
	switch n.Operator {
	case ">", ">>", "&>":
		return isDevNull(n.Right)
	}
	return false
}

func checkCommandZC1053(cmd *ast.SimpleCommand, isSilenced bool, violations *[]Violation) {
	if isSilenced {
		return
	}
	name, ok := cmd.Name.(*ast.Identifier)
	if !ok {
		return
	}
	switch name.Value {
	case "grep", "egrep", "fgrep", "zgrep":
	default:
		return
	}
	if zc1053HasQuietFlag(cmd.Arguments) || zc1053HasDevNullRedirect(cmd.Arguments) {
		return
	}
	*violations = append(*violations, Violation{
		KataID:  "ZC1053",
		Message: "Silence `grep` output in conditions. Use `grep -q` or redirect to `/dev/null`.",
		Line:    name.Token.Line,
		Column:  name.Token.Column,
		Level:   SeverityStyle,
	})
}

// zc1053ValueFlags are the single-letter grep options that consume the rest
// of their cluster as a value (`-e PATTERN`, `-m NUM`, `-A NUM`). A `q` after
// one of them is that value, not the quiet flag: `grep -eq f` searches for
// the pattern `q`.
const zc1053ValueFlags = "efmABCdD"

// zc1053HasQuietFlag reports whether the arguments carry a real quiet flag.
// Only an unquoted option word counts — a quoted `"-quiet"` is the search
// pattern — and scanning stops at `--`, after which every word is an operand.
func zc1053HasQuietFlag(args []ast.Expression) bool {
	skipNext := false
	for _, arg := range args {
		if skipNext {
			skipNext = false
			continue
		}
		word, quoted := zc1053ArgWord(arg)
		if quoted || !strings.HasPrefix(word, "-") || word == "-" {
			continue
		}
		if word == "--" {
			return false
		}
		if strings.HasPrefix(word, "--") {
			if word == "--quiet" || word == "--silent" {
				return true
			}
			continue
		}
		quiet, wantsValue := zc1053ScanCluster(word)
		if quiet {
			return true
		}
		skipNext = wantsValue
	}
	return false
}

// zc1053ScanCluster walks a short-option cluster left to right, reporting
// whether it enables quiet mode and whether it ends on an option whose value
// is the following word (`grep -e q`).
func zc1053ScanCluster(word string) (quiet, wantsValue bool) {
	for i := 1; i < len(word); i++ {
		c := word[i]
		if c == 'q' {
			return true, false
		}
		if strings.IndexByte(zc1053ValueFlags, c) >= 0 {
			// The remainder of the cluster is this option's value; when the
			// cluster ends here the value is the next word instead.
			return false, i == len(word)-1
		}
	}
	return false, false
}

// zc1053HasDevNullRedirect reports whether the arguments carry a redirection
// of stdout to /dev/null. The parser folds a redirection into the argument
// list rather than building a redirection node, so the operator arrives glued
// to its target (`>/dev/null`) or as two adjacent words (`> /dev/null`).
// A stderr-only redirect (`2>/dev/null`) leaves stdout live and does not
// count, and a quoted `'>/dev/null'` is a search pattern, not a redirection.
func zc1053HasDevNullRedirect(args []ast.Expression) bool {
	for i, arg := range args {
		word, quoted := zc1053ArgWord(arg)
		if quoted {
			continue
		}
		op, target := zc1053SplitRedirect(word)
		if op == "" || !zc1053RedirectsStdout(op) {
			continue
		}
		if target == "" && i+1 < len(args) {
			target, _ = zc1053ArgWord(args[i+1])
		}
		if zc1053UnquoteWord(target) == "/dev/null" {
			return true
		}
	}
	return false
}

// zc1053SplitRedirect splits a word into its leading redirection operator
// (with any file-descriptor prefix) and the target that follows it. It
// returns an empty operator when the word does not open a redirection.
func zc1053SplitRedirect(word string) (op, target string) {
	i := 0
	for i < len(word) && word[i] >= '0' && word[i] <= '9' {
		i++
	}
	start := i
	for i < len(word) && (word[i] == '>' || word[i] == '&' || word[i] == '|') {
		i++
	}
	if i == start {
		return "", ""
	}
	return word[:i], word[i:]
}

// zc1053RedirectsStdout reports whether a redirection operator sends stdout
// to its target. A bare operator and an explicit `1` both mean stdout; any
// other file descriptor (notably `2`) does not.
func zc1053RedirectsStdout(op string) bool {
	switch strings.TrimPrefix(op, "1") {
	case ">", ">>", "&>", ">&", ">|":
		return true
	}
	return false
}

// zc1053ArgWord renders an argument as its source word and reports whether it
// opened with a quote, in which case it is data rather than shell syntax.
func zc1053ArgWord(arg ast.Expression) (word string, quoted bool) {
	if lit, ok := arg.(*ast.StringLiteral); ok {
		return lit.Value, zc1053IsQuoted(lit.Value)
	}
	concat, ok := arg.(*ast.ConcatenatedExpression)
	if !ok {
		return getStringValueZC1053(arg), false
	}
	var sb strings.Builder
	for i, part := range concat.Parts {
		text := zc1053PartText(part)
		if i == 0 && zc1053IsQuoted(text) {
			return text, true
		}
		sb.WriteString(text)
	}
	return sb.String(), false
}

// zc1053PartText renders one piece of a concatenated word. A string literal
// keeps its quotes, which is what distinguishes a redirection from a quoted
// search pattern.
func zc1053PartText(part ast.Expression) string {
	switch n := part.(type) {
	case *ast.StringLiteral:
		return n.Value
	case *ast.Identifier:
		return n.Value
	}
	return part.String()
}

// zc1053IsQuoted reports whether a word opens with a quote character.
func zc1053IsQuoted(word string) bool {
	return len(word) > 0 && (word[0] == '\'' || word[0] == '"')
}

// zc1053UnquoteWord strips one layer of surrounding quotes from a word.
func zc1053UnquoteWord(word string) string {
	if len(word) >= 2 && (word[0] == '"' || word[0] == '\'') && word[len(word)-1] == word[0] {
		return word[1 : len(word)-1]
	}
	return word
}

func isDevNull(node ast.Node) bool {
	val := getStringValueZC1053(node)
	// Remove quotes
	if len(val) >= 2 && (val[0] == '"' || val[0] == '\'') {
		val = val[1 : len(val)-1]
	}
	return val == "/dev/null"
}

func getStringValueZC1053(node ast.Node) string {
	switch n := node.(type) {
	case *ast.StringLiteral:
		return n.Value
	case *ast.Identifier:
		// An unquoted redirection target (`> /dev/null`) parses as a bare
		// identifier, so the string form has to read it too.
		return n.Value
	case *ast.ConcatenatedExpression:
		var sb strings.Builder
		for _, p := range n.Parts {
			sb.WriteString(getStringValueZC1053(p))
		}
		return sb.String()
	}
	return ""
}

func init() {
	RegisterKata(ast.SimpleCommandNode, Kata{
		ID:          "ZC1054",
		Title:       "Use POSIX classes in regex/glob",
		Description: "Ranges like `[a-z]` are locale-dependent. Use `[[:lower:]]` or `[a-z]` with `LC_ALL=C` to be explicit.",
		Severity:    SeverityStyle,
		Check:       checkZC1054,
	})
}

// rangeRegex matches a character range whose collation order is
// locale-dependent: at least one endpoint must be alphabetic. Pure-digit
// ranges like `[0-9]` or `[0-7]` are POSIX-portable (the digits `0`-`9`
// are guaranteed contiguous and ordered in every locale), so they are not
// flagged. Only an alphabetic endpoint (`[a-z]`, `[A-Z]`, `[a-Z]`) makes
// the range sensitive to the active collation sequence.
var rangeRegex = regexp.MustCompile(`\[([a-zA-Z]-[a-zA-Z0-9]|[a-zA-Z0-9]-[a-zA-Z])\]`)

func checkZC1054(node ast.Node) []Violation {
	cmd, ok := node.(*ast.SimpleCommand)
	if !ok {
		return nil
	}

	violations := []Violation{}

	for _, arg := range cmd.Arguments {
		val := getStringValueZC1054(arg)
		if rangeRegex.MatchString(val) {
			// Avoid flagging if it looks like a POSIX class like [[:lower:]]
			// But regex `\[[a-z]-[a-z]\]` matches `[a-z]` but not `[[:lower:]]`
			// Wait, `[[:lower:]]` contains `[:` which is not `[a-z]-[a-z]`.
			// So it should be safe.

			violations = append(violations, Violation{
				KataID:  "ZC1054",
				Message: "Ranges like `[a-z]` are locale-dependent. Use POSIX classes like `[[:lower:]]` or `[[:digit:]]`.",
				Line:    arg.TokenLiteralNode().Line,
				Column:  arg.TokenLiteralNode().Column,
				Level:   SeverityStyle,
			})
		}
	}

	return violations
}

func getStringValueZC1054(node ast.Node) string {
	switch n := node.(type) {
	case *ast.StringLiteral:
		return n.Value
	case *ast.Identifier:
		return n.Value
	case *ast.PrefixExpression:
		// Reconstruct -z, !foo, etc.
		// Right is Expression.
		return n.Operator + getStringValueZC1054(n.Right)
	case *ast.ConcatenatedExpression:
		var sb strings.Builder
		for _, p := range n.Parts {
			sb.WriteString(getStringValueZC1054(p))
		}
		return sb.String()
	}
	return node.String() // Fallback to String() for other types
}

func init() {
	RegisterKata(ast.InfixExpressionNode, Kata{
		ID:    "ZC1055",
		Title: "Use `[[ -n/-z ]]` for empty string checks",
		Description: "Comparing with empty string is less idiomatic than using `[[ -z $var ]]` (is empty) " +
			"or `[[ -n $var ]]` (is not empty).",
		Severity: SeverityStyle,
		Check:    checkZC1055,
		Fix:      fixZC1055,
	})
}

func checkZC1055(node ast.Node) []Violation {
	expr, ok := node.(*ast.InfixExpression)
	if !ok {
		return nil
	}

	// Check for == "" or != ""
	if expr.Operator != "==" && expr.Operator != "!=" {
		return nil
	}

	// Check if either side is empty string literal
	isEmptyString := func(n ast.Node) bool {
		if str, ok := n.(*ast.StringLiteral); ok {
			// Check for "" or ''
			val := str.Value
			return val == `""` || val == `''`
		}
		return false
	}

	if isEmptyString(expr.Left) || isEmptyString(expr.Right) {
		opSuggestion := "-z"
		if expr.Operator == "!=" {
			opSuggestion = "-n"
		}

		return []Violation{{
			KataID:  "ZC1055",
			Message: "Use `[[ " + opSuggestion + " ... ]]` instead of comparing with empty string.",
			Line:    expr.TokenLiteralNode().Line,
			Column:  expr.TokenLiteralNode().Column,
			Level:   SeverityStyle,
		}}
	}

	return nil
}

// fixZC1055 rewrites `$var == ""` / `$var != ""` into `-z $var` /
// `-n $var` respectively. The span covers the full infix expression
// so `[[ $var == "" ]]` ends up as `[[ -z $var ]]`. Handles both
// left-side and right-side empty-string positions.
func fixZC1055(node ast.Node, v Violation, source []byte) []FixEdit {
	expr, ok := node.(*ast.InfixExpression)
	if !ok || (expr.Operator != "==" && expr.Operator != "!=") {
		return nil
	}
	varNode, emptyNode, emptyLen, ok := zc1055SplitOperands(expr)
	if !ok {
		return nil
	}
	varOffset, emptyOffset, ok := zc1055OperandOffsets(source, varNode, emptyNode)
	if !ok {
		return nil
	}
	start := varOffset
	if emptyOffset < start {
		start = emptyOffset
	}
	end := emptyOffset + emptyLen
	if varEnd := varOffset + identOrVarLen(source, varOffset); varEnd > end {
		end = varEnd
	}
	op := "-z"
	if expr.Operator == "!=" {
		op = "-n"
	}
	varText := string(source[varOffset : varOffset+identOrVarLen(source, varOffset)])
	line, col := v.Line, v.Column
	if startLine, startCol := byteOffsetToLineColZC1055(source, start); startLine > 0 {
		line, col = startLine, startCol
	}
	return []FixEdit{{
		Line:    line,
		Column:  col,
		Length:  end - start,
		Replace: op + " " + varText,
	}}
}

// zc1055SplitOperands locates the empty-string literal side of a
// `==` / `!=` infix and returns the variable side, the empty side,
// and the length of the empty literal.
func zc1055SplitOperands(expr *ast.InfixExpression) (varNode, emptyNode ast.Node, emptyLen int, ok bool) {
	if hit, n := zc1055IsEmptyLiteral(expr.Left); hit {
		return expr.Right, expr.Left, n, true
	}
	if hit, n := zc1055IsEmptyLiteral(expr.Right); hit {
		return expr.Left, expr.Right, n, true
	}
	return nil, nil, 0, false
}

func zc1055IsEmptyLiteral(n ast.Node) (bool, int) {
	str, ok := n.(*ast.StringLiteral)
	if !ok {
		return false, 0
	}
	if str.Value == `""` || str.Value == `''` {
		return true, len(str.Value)
	}
	return false, 0
}

func zc1055OperandOffsets(source []byte, varNode, emptyNode ast.Node) (int, int, bool) {
	varExpr, vok := varNode.(ast.Expression)
	emptyExpr, eok := emptyNode.(ast.Expression)
	if !vok || !eok {
		return 0, 0, false
	}
	varTok := varExpr.TokenLiteralNode()
	emptyTok := emptyExpr.TokenLiteralNode()
	if varTok.Line == 0 || emptyTok.Line == 0 {
		return 0, 0, false
	}
	varOff := LineColToByteOffset(source, varTok.Line, varTok.Column)
	emptyOff := LineColToByteOffset(source, emptyTok.Line, emptyTok.Column)
	if varOff < 0 || emptyOff < 0 {
		return 0, 0, false
	}
	return varOff, emptyOff, true
}

// identOrVarLen returns the byte length of an identifier or variable
// token that starts at offset. Variables may begin with `$`, `${`,
// or a plain identifier run. We scan until whitespace / delimiter so
// composite words like `$var.ext` stay together.
func identOrVarLen(source []byte, offset int) int {
	if offset < 0 || offset >= len(source) {
		return 0
	}
	n := 0
	depth := 0
	for offset+n < len(source) {
		c := source[offset+n]
		if c == ' ' || c == '\t' || c == '\n' {
			break
		}
		if depth == 0 {
			switch c {
			case ';', '|', '&', ')', ']', '}':
				return n
			}
		}
		if c == '{' || c == '(' {
			depth++
		} else if c == '}' || c == ')' {
			if depth > 0 {
				depth--
			}
		}
		n++
	}
	return n
}

func byteOffsetToLineColZC1055(source []byte, offset int) (int, int) {
	if offset < 0 || offset > len(source) {
		return -1, -1
	}
	line := 1
	col := 1
	for i := 0; i < offset; i++ {
		if source[i] == '\n' {
			line++
			col = 1
			continue
		}
		col++
	}
	return line, col
}

func init() {
	RegisterKata(ast.SimpleCommandNode, Kata{
		ID:    "ZC1056",
		Title: "Avoid `$((...))` as a statement",
		Description: "Using `$((...))` as a statement tries to execute the result as a command. " +
			"Use `((...))` for arithmetic evaluation/assignment.",
		Severity: SeverityStyle,
		Check:    checkZC1056,
	})
}

func checkZC1056(node ast.Node) []Violation {
	cmd, ok := node.(*ast.SimpleCommand)
	if !ok {
		return nil
	}

	// Check if the command Name is a DollarParenExpression (arithmetic)
	var dpe *ast.DollarParenExpression

	if d, ok := cmd.Name.(*ast.DollarParenExpression); ok {
		dpe = d
	} else if concat, ok := cmd.Name.(*ast.ConcatenatedExpression); ok {
		if len(concat.Parts) == 1 {
			if d, ok := concat.Parts[0].(*ast.DollarParenExpression); ok {
				dpe = d
			}
		}
	}

	if dpe == nil {
		return nil
	}

	// Check if it is an arithmetic expression, not a command substitution.
	// Our parser distinguishes:
	// $(( ... )) -> Command is usually Infix/Prefix/Identifier/Integer/Grouped
	// $( ... )   -> Command is usually SimpleCommand (via parseCommandList)

	isArithmetic := true

	switch dpe.Command.(type) {
	case *ast.SimpleCommand:
		// $(cmd)
		isArithmetic = false
	case *ast.ConcatenatedExpression:
		// $(cmd arg)
		isArithmetic = false
	}

	if isArithmetic {
		return []Violation{{
			KataID:  "ZC1056",
			Message: "Avoid `$((...))` as a statement. It executes the result. Use `((...))` for arithmetic.",
			Line:    dpe.TokenLiteralNode().Line,
			Column:  dpe.TokenLiteralNode().Column,
			Level:   SeverityStyle,
		}}
	}

	return nil
}

func init() {
	RegisterKata(ast.SimpleCommandNode, Kata{
		ID:    "ZC1057",
		Title: "Avoid `ls` in assignments",
		Description: "Assigning the output of `ls` to a variable is fragile. " +
			"Use globs or arrays (e.g. `files=(*)`) to handle filenames correctly.",
		Severity: SeverityStyle,
		Check:    checkZC1057,
	})
	RegisterKata(ast.InfixExpressionNode, Kata{
		ID:    "ZC1057",
		Title: "Avoid `ls` in assignments",
		Description: "Assigning the output of `ls` to a variable is fragile. " +
			"Use globs or arrays (e.g. `files=(*)`) to handle filenames correctly.",
		Severity: SeverityStyle,
		Check:    checkZC1057,
	})
}

func checkZC1057(node ast.Node) []Violation {
	violations := []Violation{}

	checkAssignment := func(expr ast.Expression) {
		// Check if expr is an assignment to `ls` output
		// Usually ConcatenatedExpression: [Ident(var), String(=), DollarParen(ls)]
		if concat, ok := expr.(*ast.ConcatenatedExpression); ok {
			hasEquals := false
			for _, part := range concat.Parts {
				if str, ok := part.(*ast.StringLiteral); ok && str.Value == "=" {
					hasEquals = true
					continue
				}
				if hasEquals {
					// Check RHS for ls substitution
					if isLsSubstitution(part) {
						violations = append(violations, Violation{
							KataID:  "ZC1057",
							Message: "Avoid assigning `ls` output to a variable. Use globs (e.g. `files=(*)`) instead.",
							Line:    part.TokenLiteralNode().Line,
							Column:  part.TokenLiteralNode().Column,
							Level:   SeverityStyle,
						})
					}
				}
			}
		}
	}

	switch n := node.(type) {
	case *ast.SimpleCommand:
		checkAssignment(n.Name)
		for _, arg := range n.Arguments {
			checkAssignment(arg)
		}
	case *ast.InfixExpression:
		if n.Operator == "=" {
			if isLsSubstitution(n.Right) {
				violations = append(violations, Violation{
					KataID:  "ZC1057",
					Message: "Avoid assigning `ls` output to a variable. Use globs (e.g. `files=(*)`) instead.",
					Line:    n.TokenLiteralNode().Line,
					Column:  n.TokenLiteralNode().Column,
					Level:   SeverityStyle,
				})
			}
		}
	}

	return violations
}

func isLsSubstitution(node ast.Node) bool {
	// Reuse logic from ZC1050?
	// ZC1050 `getCommandFromSubstitution` returns the command.
	// We check if command is `ls`.

	var cmd ast.Node

	switch n := node.(type) {
	case *ast.CommandSubstitution:
		cmd = n.Command
	case *ast.DollarParenExpression:
		cmd = n.Command
	default:
		return false
	}

	// Check if cmd is `ls`
	// cmd can be SimpleCommand or Infix (pipeline).
	// If simple command `ls ...`
	if simple, ok := cmd.(*ast.SimpleCommand); ok {
		if name, ok := simple.Name.(*ast.Identifier); ok && name.Value == "ls" {
			return true
		}
	}
	return false
}

func init() {
	RegisterKata(ast.SimpleCommandNode, Kata{
		ID:    "ZC1058",
		Title: "Avoid `sudo` with redirection",
		Description: "Redirecting output of `sudo` (e.g. `sudo cmd > /file`) fails if the current user " +
			"doesn't have permission. Use `| sudo tee /file` instead.",
		Severity: SeverityStyle,
		Check:    checkZC1058,
	})
}

func checkZC1058(node ast.Node) []Violation {
	cmd, ok := node.(*ast.SimpleCommand)
	if !ok {
		return nil
	}

	if name, ok := cmd.Name.(*ast.Identifier); !ok || name.Value != "sudo" {
		return nil
	}

	violations := []Violation{}

	for _, arg := range cmd.Arguments {
		argStr := arg.String()
		argStr = strings.Trim(argStr, "\"'")
		if argStr == ">" || argStr == ">>" {
			violations = append(violations, Violation{
				KataID:  "ZC1058",
				Message: "Redirecting `sudo` output happens as the current user. Use `| sudo tee file` to write with privileges.",
				Line:    arg.TokenLiteralNode().Line,
				Column:  arg.TokenLiteralNode().Column,
				Level:   SeverityStyle,
			})
		}
	}

	return violations
}

func init() {
	RegisterKata(ast.SimpleCommandNode, Kata{
		ID:    "ZC1059",
		Title: "Use `${var:?}` for `rm` arguments",
		Description: "Deleting a directory based on a variable is dangerous if the variable is empty or unset. " +
			"Use `${var:?}` to fail if empty, or check explicitly.",
		Severity: SeverityWarning,
		Check:    checkZC1059,
	})
}

func checkZC1059(node ast.Node) []Violation {
	cmd, ok := node.(*ast.SimpleCommand)
	if !ok {
		return nil
	}

	if name, ok := cmd.Name.(*ast.Identifier); !ok || name.Value != "rm" {
		return nil
	}

	violations := []Violation{}

	for _, arg := range cmd.Arguments {
		isUnsafeVar := false

		switch n := arg.(type) {
		case *ast.PrefixExpression:
			if n.Operator == "$" {
				isUnsafeVar = true // $VAR
			}
		case *ast.ArrayAccess:
			isUnsafeVar = !rmHasEffectiveGuard(n)
		case *ast.StringLiteral:
			isUnsafeVar = zc1059UnguardedString(n.Value)
		}

		if isUnsafeVar {
			violations = append(violations, Violation{
				KataID:  "ZC1059",
				Message: "Use `${var:?}` or ensure the variable is set before using it in `rm`.",
				Line:    arg.TokenLiteralNode().Line,
				Column:  arg.TokenLiteralNode().Column,
				Level:   SeverityWarning,
			})
		}
	}

	return violations
}

// ZC1059 checks quoted arguments that begin with an expansion.
func zc1059UnguardedString(s string) bool {
	if !strings.HasPrefix(s, `"$`) || (strings.HasPrefix(s, `"${`) && !strings.HasSuffix(s, `}"`)) {
		return false
	}
	return rmUnguardedQuotedParameter(s)
}

// Double quotes keep the whole word in a single string token. Skip each
// complete guard, including its message, before checking the next expansion.
var rmQuotedGuard = regexp.MustCompile(`^\$\{(?:==)?\w+(?:\[[^\]]+\])?:\?`)

func rmUnguardedQuotedParameter(s string) bool {
	if len(s) < 4 || s[0] != '"' || s[len(s)-1] != '"' {
		return false
	}
	for i := 1; i+2 < len(s); i++ {
		if s[i] == '\\' {
			i++
			continue
		}
		if s[i] != '$' {
			continue
		}
		if !rmQuotedGuard.MatchString(s[i:]) {
			return true
		}
		end := quotedExpansionEnd(s, i+1)
		if end < 0 {
			return true
		}
		i = end - 1
	}
	return false
}

// quotedExpansionEnd returns the byte after a balanced ${...} or $(...)
// starting at the opening delimiter, or -1 for an incomplete expansion.
func quotedExpansionEnd(s string, open int) int {
	var scan unquotedArgScan
	for i := open; i < len(s); i++ {
		if s[i] == '\\' {
			i++
			continue
		}
		scan.advance(s[i])
		if scan.atTopLevel() {
			return i + 1
		}
	}
	return -1
}

func init() {
	RegisterKata(ast.InfixExpressionNode, Kata{
		ID:    "ZC1060",
		Title: "Avoid `ps | grep` without exclusion",
		Description: "`ps | grep pattern` often matches the grep process itself. " +
			"Use `grep [p]attern`, `pgrep`, or exclude grep with `grep -v grep`.",
		Severity: SeverityStyle,
		Check:    checkZC1060,
	})
}

func checkZC1060(node ast.Node) []Violation {
	pipe, ok := node.(*ast.InfixExpression)
	if !ok || pipe.Operator != "|" {
		return nil
	}

	// Check if left command is `ps`
	if !isCommandName(pipe.Left, "ps") {
		return nil
	}

	// Check if right command is `grep`
	if !isCommandName(pipe.Right, "grep") {
		return nil
	}

	// Check if grep arguments exclude the grep process
	// Strategies:
	// 1. `grep -v grep` (chained pipe?)
	//    If pipe.Right is `grep`, we only see `grep ...`.
	//    If user does `ps | grep foo | grep -v grep`, the parsing structure is `(ps | grep foo) | grep -v grep`.
	//    So we are looking at `ps | grep foo`. The parent pipe handles the exclusion?
	//    We can't see the parent here easily.
	//    BUT, `ps | grep foo` is inherently risky unless `foo` uses `[]`.
	// 2. Pattern uses `[]`. e.g. `grep [f]oo`.

	// We inspect `grep` arguments.
	cmd, ok := pipe.Right.(*ast.SimpleCommand)
	if !ok {
		return nil // complex command
	}

	hasExclusion := false

	for _, arg := range cmd.Arguments {
		// Check if arg contains `[` and `]`.
		val := getStringValueZC1060(arg)
		// Naive check for `[...]` pattern
		// If it starts with - (flag), ignore unless it is -v grep?
		// But we only check THIS grep.

		if len(val) > 0 && val[0] != '-' {
			// Assume this is the pattern
			// Check for brackets
			for i := 0; i < len(val); i++ {
				if val[i] == '[' {
					// Look for closing ]
					for j := i + 1; j < len(val); j++ {
						if val[j] == ']' {
							hasExclusion = true
							break
						}
					}
				}
			}
		}
	}

	if !hasExclusion {
		return []Violation{{
			KataID:  "ZC1060",
			Message: "`ps | grep pattern` matches the grep process itself. Use `grep [p]attern` to exclude the grep process.",
			Line:    pipe.TokenLiteralNode().Line,
			Column:  pipe.TokenLiteralNode().Column,
			Level:   SeverityStyle,
		}}
	}

	return nil
}

func isCommandName(node ast.Node, name string) bool {
	if cmd, ok := node.(*ast.SimpleCommand); ok {
		if ident, ok := cmd.Name.(*ast.Identifier); ok {
			return ident.Value == name
		}
	}
	return false
}

func getStringValueZC1060(node ast.Node) string {
	switch n := node.(type) {
	case *ast.StringLiteral:
		return n.Value
	case *ast.ConcatenatedExpression:
		// Simplify
		return ""
	case *ast.Identifier:
		return n.Value
	}
	return ""
}

func init() {
	RegisterKata(ast.SimpleCommandNode, Kata{
		ID:          "ZC1061",
		Title:       "Prefer `{start..end}` over `seq`",
		Description: "Using `seq` creates an external process. Zsh supports integer range expansion natively: `{1..10}`.",
		Severity:    SeverityStyle,
		Check:       checkZC1061,
		Fix:         fixZC1061,
	})
}

// fixZC1061 rewrites `seq M` / `seq M N` / `seq M S N` with integer
// literal arguments into Zsh's brace range expansion `{M..N}` or
// `{M..N..S}`. Forms with `-s sep` separator, variable arguments,
// or floats are left alone because the rewrite semantics differ.
func fixZC1061(node ast.Node, v Violation, source []byte) []FixEdit {
	cmd, ok := node.(*ast.SimpleCommand)
	if !ok {
		return nil
	}
	ident, ok := cmd.Name.(*ast.Identifier)
	if !ok || ident.Value != "seq" {
		return nil
	}
	if len(cmd.Arguments) == 0 || len(cmd.Arguments) > 3 {
		return nil
	}
	nums := make([]string, 0, len(cmd.Arguments))
	for _, arg := range cmd.Arguments {
		s := arg.String()
		if !isAllDigits(s) {
			return nil
		}
		nums = append(nums, s)
	}
	var rng string
	switch len(nums) {
	case 1:
		rng = "{1.." + nums[0] + "}"
	case 2:
		rng = "{" + nums[0] + ".." + nums[1] + "}"
	case 3:
		rng = "{" + nums[0] + ".." + nums[2] + ".." + nums[1] + "}"
	}
	// Replace from the `seq` command name through the last argument
	// so the whole invocation becomes a single brace expansion.
	start := LineColToByteOffset(source, v.Line, v.Column)
	if start < 0 {
		return nil
	}
	lastArg := cmd.Arguments[len(cmd.Arguments)-1]
	lastTok := lastArg.TokenLiteralNode()
	lastOff := LineColToByteOffset(source, lastTok.Line, lastTok.Column)
	if lastOff < 0 {
		return nil
	}
	end := lastOff + len(lastTok.Literal)
	if end <= start {
		return nil
	}
	return []FixEdit{{
		Line:    v.Line,
		Column:  v.Column,
		Length:  end - start,
		Replace: rng,
	}}
}

func isAllDigits(s string) bool {
	if len(s) == 0 {
		return false
	}
	for i := 0; i < len(s); i++ {
		if s[i] < '0' || s[i] > '9' {
			return false
		}
	}
	return true
}

func checkZC1061(node ast.Node) []Violation {
	cmd, ok := node.(*ast.SimpleCommand)
	if !ok {
		return nil
	}

	// Check if command is seq
	if name, ok := cmd.Name.(*ast.Identifier); ok && name.Value == "seq" {
		return []Violation{{
			KataID:  "ZC1061",
			Message: "Prefer `{start..end}` range expansion over `seq`. It is built-in and faster.",
			Line:    name.Token.Line,
			Column:  name.Token.Column,
			Level:   SeverityStyle,
		}}
	}

	return nil
}

func init() {
	RegisterKata(ast.SimpleCommandNode, Kata{
		ID:          "ZC1062",
		Title:       "Prefer `grep -E` over `egrep`",
		Description: "`egrep` is deprecated. Use `grep -E` instead.",
		Severity:    SeverityInfo,
		Check:       checkZC1062,
		Fix:         fixZC1062,
	})
}

// fixZC1062 rewrites `egrep` to `grep -E` at the command name
// position. Single replacement — arguments stay untouched.
func fixZC1062(node ast.Node, v Violation, source []byte) []FixEdit {
	cmd, ok := node.(*ast.SimpleCommand)
	if !ok {
		return nil
	}
	ident, ok := cmd.Name.(*ast.Identifier)
	if !ok || ident.Value != "egrep" {
		return nil
	}
	return []FixEdit{{
		Line:    v.Line,
		Column:  v.Column,
		Length:  len("egrep"),
		Replace: "grep -E",
	}}
}

func checkZC1062(node ast.Node) []Violation {
	cmd, ok := node.(*ast.SimpleCommand)
	if !ok {
		return nil
	}

	if name, ok := cmd.Name.(*ast.Identifier); ok && name.Value == "egrep" {
		return []Violation{{
			KataID:  "ZC1062",
			Message: "`egrep` is deprecated. Use `grep -E` instead.",
			Line:    name.Token.Line,
			Column:  name.Token.Column,
			Level:   SeverityInfo,
		}}
	}

	return nil
}

func init() {
	RegisterKata(ast.SimpleCommandNode, Kata{
		ID:          "ZC1063",
		Title:       "Prefer `grep -F` over `fgrep`",
		Description: "`fgrep` is deprecated. Use `grep -F` instead.",
		Severity:    SeverityInfo,
		Check:       checkZC1063,
		Fix:         fixZC1063,
	})
}

// fixZC1063 rewrites `fgrep` to `grep -F` at the command name
// position. Single replacement — arguments stay untouched.
func fixZC1063(node ast.Node, v Violation, source []byte) []FixEdit {
	cmd, ok := node.(*ast.SimpleCommand)
	if !ok {
		return nil
	}
	ident, ok := cmd.Name.(*ast.Identifier)
	if !ok || ident.Value != "fgrep" {
		return nil
	}
	return []FixEdit{{
		Line:    v.Line,
		Column:  v.Column,
		Length:  len("fgrep"),
		Replace: "grep -F",
	}}
}

func checkZC1063(node ast.Node) []Violation {
	cmd, ok := node.(*ast.SimpleCommand)
	if !ok {
		return nil
	}

	if name, ok := cmd.Name.(*ast.Identifier); ok && name.Value == "fgrep" {
		return []Violation{{
			KataID:  "ZC1063",
			Message: "`fgrep` is deprecated. Use `grep -F` instead.",
			Line:    name.Token.Line,
			Column:  name.Token.Column,
			Level:   SeverityInfo,
		}}
	}

	return nil
}

func init() {
	RegisterKata(ast.SimpleCommandNode, Kata{
		ID:    "ZC1064",
		Title: "Prefer `command -v` over `type`",
		Description: "`type` output format varies and is not POSIX standard for checking existence. " +
			"`command -v` is quieter and standard.",
		Severity: SeverityInfo,
		Check:    checkZC1064,
		Fix:      fixZC1064,
	})
}

// fixZC1064 rewrites `type` to `command -v` at the command name
// position. Single replacement — arguments stay untouched.
func fixZC1064(node ast.Node, v Violation, source []byte) []FixEdit {
	cmd, ok := node.(*ast.SimpleCommand)
	if !ok {
		return nil
	}
	ident, ok := cmd.Name.(*ast.Identifier)
	if !ok || ident.Value != "type" {
		return nil
	}
	return []FixEdit{{
		Line:    v.Line,
		Column:  v.Column,
		Length:  len("type"),
		Replace: "command -v",
	}}
}

func checkZC1064(node ast.Node) []Violation {
	cmd, ok := node.(*ast.SimpleCommand)
	if !ok {
		return nil
	}

	if name, ok := cmd.Name.(*ast.Identifier); ok && name.Value == "type" {
		return []Violation{{
			KataID:  "ZC1064",
			Message: "Prefer `command -v` over `type`. `type` output is not stable/standard for checking command existence.",
			Line:    name.Token.Line,
			Column:  name.Token.Column,
			Level:   SeverityInfo,
		}}
	}

	return nil
}

func init() {
	RegisterKata(ast.SimpleCommandNode, Kata{
		ID:    "ZC1065",
		Title: "Ensure spaces around `[` and `[[`",
		Description: "`[condition]` is parsed as a command named `[condition]`, which likely doesn't exist. " +
			"Add spaces: `[ condition ]`.",
		Severity: SeverityError,
		Check:    checkZC1065,
	})
	// Register for DoubleBracketExpression to check `[[foo]]`
	RegisterKata(ast.DoubleBracketExpressionNode, Kata{
		ID:          "ZC1065",
		Title:       "Ensure spaces around `[` and `[[`",
		Description: "`[[condition]]` is parsed incorrectly. Add spaces: `[[ condition ]]`.",
		Severity:    SeverityError,
		Check:       checkZC1065,
	})
}

func checkZC1065(node ast.Node) []Violation {
	violations := []Violation{}

	switch n := node.(type) {
	case *ast.SimpleCommand:
		if n.Name.String() == "[" {
			// Check first arg for preceding space
			if len(n.Arguments) > 0 {
				firstArg := n.Arguments[0]
				if !firstArg.TokenLiteralNode().HasPrecedingSpace {
					violations = append(violations, Violation{
						KataID:  "ZC1065",
						Message: "Missing space after `[`. Use `[ condition ]`.",
						Line:    n.Token.Line,
						Column:  n.Token.Column,
						Level:   SeverityError,
					})
				}
			}
		}
	case *ast.DoubleBracketExpression:
		// Check the first element's own token for a preceding space.
		// Recursing to the leftmost leaf instead misfires on an array
		// subscript inside the condition (`[[ $arr[1] == x ]]`), whose
		// leaf is the subscript `[` with no preceding space.
		if len(n.Elements) > 0 {
			firstExp := n.Elements[0]
			if !firstExp.TokenLiteralNode().HasPrecedingSpace {
				violations = append(violations, Violation{
					KataID:  "ZC1065",
					Message: "Missing space after `[[`. Use `[[ condition ]]`.",
					Line:    n.Token.Line,
					Column:  n.Token.Column,
					Level:   SeverityError,
				})
			}
		}
	}

	return violations
}

func init() {
	RegisterKata(ast.ForLoopStatementNode, Kata{
		ID:    "ZC1066",
		Title: "Avoid iterating over `cat` output",
		Description: "Iterating over `cat` output is fragile because lines can contain spaces. " +
			"Use `while IFS= read -r line; do ... done < file` or `($(<file))` array expansion.",
		Severity: SeverityStyle,
		Check:    checkZC1066,
	})
}

func checkZC1066(node ast.Node) []Violation {
	loop, ok := node.(*ast.ForLoopStatement)
	if !ok {
		return nil
	}

	if loop.Items == nil {
		return nil
	}

	violations := []Violation{}

	for _, item := range loop.Items {
		// Check for $(cat ...) or `cat ...`
		// Reuse ZC1050 logic but for `cat`
		cmd := getCommandFromSubstitutionZC1066(item)
		if cmd != nil {
			if simpleCmd, ok := cmd.(*ast.SimpleCommand); ok {
				if name, ok := simpleCmd.Name.(*ast.Identifier); ok && name.Value == "cat" {
					violations = append(violations, Violation{
						KataID:  "ZC1066",
						Message: "Avoid iterating over `cat` output. Use `while read` loop or `($(<file))` for line-based iteration.",
						Line:    item.TokenLiteralNode().Line,
						Column:  item.TokenLiteralNode().Column,
						Level:   SeverityStyle,
					})
				}
			}
		}
	}

	return violations
}

func getCommandFromSubstitutionZC1066(node ast.Node) ast.Node {
	switch n := node.(type) {
	case *ast.CommandSubstitution:
		return n.Command
	case *ast.DollarParenExpression:
		return n.Command
	case *ast.ConcatenatedExpression:
		// Check if any part is a substitution of cat
		for _, part := range n.Parts {
			if cmd := getCommandFromSubstitutionZC1066(part); cmd != nil {
				return cmd
			}
		}
	}
	return nil
}

func init() {
	RegisterKata(ast.SimpleCommandNode, Kata{
		ID:    "ZC1067",
		Title: "Separate `export` and assignment to avoid masking return codes",
		Description: "Running `export var=$(cmd)` masks the return code of `cmd`. " +
			"The exit status will be that of `export` (usually 0). " +
			"Declare the variable first or export it after assignment.",
		Severity: SeverityStyle,
		Check:    checkZC1067,
	})
}

func checkZC1067(node ast.Node) []Violation {
	cmd, ok := node.(*ast.SimpleCommand)
	if !ok {
		return nil
	}

	// Check if command is "export"
	name := cmd.Name.String()
	if name != "export" {
		return nil
	}

	violations := []Violation{}

	for _, arg := range cmd.Arguments {
		if containsSubstitutionAfterEquals(arg) {
			violations = append(violations, Violation{
				KataID: "ZC1067",
				Message: "Exporting and assigning a command substitution in one step masks the return value. " +
					"Use `var=$(cmd); export var`.",
				Line:   cmd.Token.Line,
				Column: cmd.Token.Column,
				Level:  SeverityStyle,
			})
		}
	}

	return violations
}

func containsSubstitutionAfterEquals(expr ast.Expression) bool {
	if stringIndex(expr.String(), "=") < 0 {
		return false
	}

	// Now check if it contains a command substitution
	return containsSubst(expr)
}

func stringIndex(s, substr string) int {
	for i := 0; i <= len(s)-len(substr); i++ {
		if s[i:i+len(substr)] == substr {
			return i
		}
	}
	return -1
}

func isSubstitution(n ast.Node) bool {
	switch n.(type) {
	case *ast.CommandSubstitution, *ast.DollarParenExpression:
		return true
	}
	return false
}

func containsSubst(n ast.Node) bool {
	found := false
	ast.Walk(n, func(node ast.Node) bool {
		if isSubstitution(node) {
			found = true
			return false
		}
		return true
	})
	return found
}

func init() {
	kata := Kata{
		ID:    "ZC1068",
		Title: "Use `add-zsh-hook` instead of defining hook functions directly",
		Description: "Defining special functions like `precmd`, `preexec`, `chpwd`, etc. directly overwrites any " +
			"previously defined hooks. Use `autoload -Uz add-zsh-hook; add-zsh-hook <hook> <function>` " +
			"to append to the hook list safely.",
		Severity: SeverityInfo,
		Check:    checkZC1068,
	}
	RegisterKata(ast.FunctionDefinitionNode, kata)
	RegisterKata(ast.FunctionLiteralNode, kata)
}

func checkZC1068(node ast.Node) []Violation {
	var name string
	var tokenLine, tokenCol int

	switch n := node.(type) {
	case *ast.FunctionDefinition:
		if n.Name == nil {
			return nil
		}
		name = n.Name.Value
		tokenLine = n.Token.Line
		tokenCol = n.Token.Column
	case *ast.FunctionLiteral:
		if n.Name == nil {
			return nil
		}
		name = n.Name.Value
		tokenLine = n.Token.Line
		tokenCol = n.Token.Column
	default:
		return nil
	}

	// List of special hook functions in Zsh
	specialHooks := map[string]bool{
		"precmd":             true,
		"preexec":            true,
		"chpwd":              true,
		"periodic":           true,
		"zshaddhistory":      true,
		"zshexit":            true,
		"zsh_directory_name": true,
	}

	if specialHooks[name] {
		return []Violation{
			{
				KataID: "ZC1068",
				Message: "Defining `" + name + "` directly overwrites existing hooks. " +
					"Use `autoload -Uz add-zsh-hook; add-zsh-hook " + name + " my_func` instead.",
				Line:   tokenLine,
				Column: tokenCol,
				Level:  SeverityInfo,
			},
		}
	}

	return nil
}

func init() {
	RegisterKata(ast.ProgramNode, Kata{
		ID:    "ZC1069",
		Title: "Avoid `local` outside of functions",
		Description: "Retained for compatibility. In Zsh `local` is equivalent to " +
			"`typeset` and is valid at any scope (top level, sourced files, even " +
			"under `emulate sh`); the function-only restriction is Bash/POSIX-only, " +
			"so this rule no longer warns.",
		Severity: SeverityInfo,
		Check:    checkZC1069,
	})
}

// checkZC1069 is intentionally inert. In Zsh `local` is equivalent to
// `typeset` and is valid at any scope — top level, sourced files, even
// under `emulate sh` — so it is not an error outside a function (that
// restriction is Bash/POSIX-only). The original warning, its false
// "can only be used inside functions" message, and the `local`->`typeset`
// autofix were Bash-isms. The kata ID is retained per the no-removal
// policy.
func checkZC1069(_ ast.Node) []Violation {
	return nil
}

func init() {
	RegisterKata(ast.FunctionDefinitionNode, Kata{
		ID:    "ZC1070",
		Title: "Use `builtin` or `command` to avoid infinite recursion in wrapper functions",
		Description: "When defining a wrapper function with the same name as a builtin or command (e.g., `cd`), " +
			"calling the command directly inside the function causes infinite recursion. " +
			"Use `builtin cd` or `command cd`.",
		Severity: SeverityWarning,
		Check:    checkZC1070,
	})
}

func checkZC1070(node ast.Node) []Violation {
	funcDef, ok := node.(*ast.FunctionDefinition)
	if !ok {
		return nil
	}
	if funcDef.Name == nil || funcDef.Body == nil {
		return nil
	}

	name := funcDef.Name.String()

	// Only check for common builtins/commands to avoid flagging valid recursive algorithms
	targets := map[string]bool{
		"cd": true, "echo": true, "printf": true, "read": true, "source": true, ".": true,
		"eval": true, "exec": true, "exit": true, "export": true, "kill": true,
		"local": true, "pwd": true, "return": true, "set": true, "shift": true,
		"test": true, "trap": true, "typeset": true, "umask": true, "unset": true, "wait": true,
		"ls": true, "grep": true, "mkdir": true, "rm": true, "mv": true, "cp": true, "git": true,
		"dirs": true, "popd": true, "pushd": true,
	}

	if !targets[name] {
		return nil
	}

	violations := []Violation{}

	// Walk body to find self-calls
	ast.Walk(funcDef.Body, func(n ast.Node) bool {
		// Don't recurse into nested functions (they mask the name)
		if _, ok := n.(*ast.FunctionDefinition); ok && n != funcDef {
			return false
		}
		if _, ok := n.(*ast.FunctionLiteral); ok {
			return false
		}

		if cmd, ok := n.(*ast.SimpleCommand); ok {
			if cmd.Name == nil {
				return true
			}
			cmdName := cmd.Name.String()
			if cmdName == name {
				// Found self-call.
				// Check if it is "builtin name" or "command name" is handled?
				// SimpleCommand "builtin" with arg "name".
				// But here `cmd.Name` IS `name`.
				// So `builtin cd` -> Name="builtin", Args=["cd"]
				// `cd` -> Name="cd".

				// If Name == function name, it IS a recursive call.
				// Unless it is `builtin` or `command`?
				// If I write `builtin cd`, the parser sees Name="builtin".
				// So if Name matches `name`, it is NOT `builtin` or `command`.

				// Exception: `command` might not be a keyword in parser?
				// `command -v cd` -> Name="command".

				// So if `cmdName == name`, it is a direct call.

				violations = append(violations, Violation{
					KataID: "ZC1070",
					Message: "Recursive call to `" + name + "` inside `" + name + "`. " +
						"Use `builtin " + name + "` or `command " + name + "` to invoke the underlying command.",
					Line:   cmd.Token.Line,
					Column: cmd.Token.Column,
					Level:  SeverityWarning,
				})
			}
		}
		return true
	})

	return violations
}

func init() {
	RegisterKata(ast.InfixExpressionNode, Kata{
		ID:          "ZC1071",
		Title:       "Use `+=` for appending to arrays",
		Description: "Appending to an array using `arr=($arr ...)` is verbose and slower. Use `arr+=(...)` instead.",
		Severity:    SeverityWarning,
		Check:       checkZC1071,
	})
}

func checkZC1071(node ast.Node) []Violation {
	infix, ok := node.(*ast.InfixExpression)
	if !ok || infix.Operator != "=" {
		return nil
	}
	ident, ok := infix.Left.(*ast.Identifier)
	if !ok {
		return nil
	}
	// A true append needs the whole array reference PLUS at least one
	// appended element (`arr=($arr a)` ≡ `arr+=(a)`). A single-element
	// rebuild is never an append: it is an identity (`arr=($arr)`) or a
	// transform/filter (`arr=(${arr[@]:#pat})`, `arr=(${arr[@]//a/b})`).
	// The parser collapses `${arr[@]:#pat}` and a plain `${arr[@]}` to the
	// same indexed node — the `:#`/`//` modifier is not preserved — so the
	// element-count guard is what separates a filter from an append.
	arrayLit, ok := infix.Right.(*ast.ArrayLiteral)
	if !ok || len(arrayLit.Elements) < 2 {
		return nil
	}
	// Only a true append rewrites to `+=`. That means the unmodified
	// whole array sits in the FIRST element position, so every other
	// element is concatenated after it: `arr=($arr a b)` ≡ `arr+=(a b)`.
	// Receipt: `arr=(1 2); arr=($arr 9)` and `arr=(1 2); arr+=(9)` both
	// yield `1 2 9`.
	//
	// A self-reference that is NOT first is a prepend (`path=($new $path)`),
	// where `+=` would append to the wrong end. A modified reference is a
	// transform or truncate (`files=(${files##*/})`, `tokens=(${tokens[0,-2]})`),
	// where `+=` is meaningless. Both are rejected.
	if !zc1071IsWholeArrayRef(arrayLit.Elements[0], ident.Value) {
		return nil
	}

	leftToken := infix.Left.TokenLiteralNode()
	return []Violation{{
		KataID: "ZC1071",
		Message: "Appending to an array using `arr=($arr ...)` is verbose and slower. " +
			"Use `arr+=(...)` instead.",
		Line:   leftToken.Line,
		Column: leftToken.Column,
		Level:  SeverityWarning,
	}}
}

// zc1071IsWholeArrayRef reports whether n is an unmodified reference to
// the whole array varName: the bare `$arr` / `${arr}` identifier form,
// or the `${arr[@]}` subscript form. Modifier-bearing forms such as
// `${arr##*/}`, `${arr:u}`, or `${arr[0,-2]}` are deliberately excluded.
// The parser collapses `${arr##*/}` and a plain `${arr}` to the same
// indexless *ast.ArrayAccess, so the indexless subscript form is treated
// as potentially modified and does not match — only the literal `$arr`
// identifier and an explicit `[@]` subscript are accepted as whole-array.
func zc1071IsWholeArrayRef(n ast.Node, varName string) bool {
	switch v := n.(type) {
	case *ast.Identifier:
		return v.Value == "$"+varName || v.Value == "${"+varName+"}"
	case *ast.PrefixExpression:
		if v.Operator != "$" {
			return false
		}
		id, ok := v.Right.(*ast.Identifier)
		return ok && id.Value == varName
	case *ast.ArrayAccess:
		id, ok := v.Left.(*ast.Identifier)
		if !ok || id.Value != varName {
			return false
		}
		idx, ok := v.Index.(*ast.Identifier)
		return ok && idx.Value == "@"
	}
	return false
}

func init() {
	RegisterKata(ast.InfixExpressionNode, Kata{
		ID:    "ZC1072",
		Title: "Use `awk` instead of `grep | awk`",
		Description: "`grep pattern | awk '{...}'` is inefficient. " +
			"Use `awk '/pattern/ {...}'` to combine matching and processing in a single process.",
		Severity: SeverityStyle,
		Check:    checkZC1072,
	})
}

func checkZC1072(node ast.Node) []Violation {
	pipe, ok := node.(*ast.InfixExpression)
	if !ok || pipe.Operator != "|" {
		return nil
	}

	// Check left command is grep
	grepCmd, ok := pipe.Left.(*ast.SimpleCommand)
	if !ok {
		return nil
	}
	if !isCommandName(grepCmd, "grep") {
		return nil
	}

	// Check right command is awk/gawk/mawk
	awkCmd, ok := pipe.Right.(*ast.SimpleCommand)
	if !ok {
		return nil
	}
	if !isCommandName(awkCmd, "awk") && !isCommandName(awkCmd, "gawk") && !isCommandName(awkCmd, "mawk") {
		return nil
	}

	// Check grep flags. If flags are complex (like -r, -v, -l), we might skip warning.
	// But `grep | awk` is almost always replaceable.
	// Only if grep does something awk can't easily do (like -r recursive search) should we allow it?
	// Awk doesn't do recursive directory search by default.
	// So if grep has `-r` or `-R`, it's valid.

	if hasRecursiveFlag(grepCmd) {
		return nil
	}

	return []Violation{{
		KataID:  "ZC1072",
		Message: "Use `awk '/pattern/ {...}'` instead of `grep pattern | awk '{...}'` to avoid a pipeline.",
		Line:    pipe.TokenLiteralNode().Line,
		Column:  pipe.TokenLiteralNode().Column,
		Level:   SeverityStyle,
	}}
}

func hasRecursiveFlag(cmd *ast.SimpleCommand) bool {
	for _, arg := range cmd.Arguments {
		val := arg.String()
		// Remove quotes
		val = strings.Trim(val, "\"'")
		if strings.HasPrefix(val, "-") {
			if val == "-r" || val == "-R" || val == "--recursive" {
				return true
			}
			// Combined flags e.g. -rn (must ensure it's not a long flag like --recursive checked above)
			if !strings.HasPrefix(val, "--") && (strings.Contains(val, "r") || strings.Contains(val, "R")) {
				return true
			}
		}
	}
	return false
}

func init() {
	RegisterKata(ast.ArithmeticCommandNode, Kata{
		ID:          "ZC1073",
		Title:       "Unnecessary use of `$` in arithmetic expressions",
		Description: "Variables in `((...))` do not need `$` prefix. Use `(( var > 0 ))` instead of `(( $var > 0 ))`.",
		Severity:    SeverityStyle,
		Check:       checkZC1073,
		Fix:         fixZC1073,
	})
}

// fixZC1073 deletes the leading `$` from a variable used inside
// `(( … ))`. The violation coordinates already point at the `$`
// byte, so a single zero-replacement edit removes it. A second pass
// won't re-trigger because the identifier no longer carries `$`.
func fixZC1073(_ ast.Node, v Violation, source []byte) []FixEdit {
	off := LineColToByteOffset(source, v.Line, v.Column)
	if off < 0 || off >= len(source) || source[off] != '$' {
		return nil
	}
	return []FixEdit{{
		Line:    v.Line,
		Column:  v.Column,
		Length:  1,
		Replace: "",
	}}
}

func checkZC1073(node ast.Node) []Violation {
	cmd, ok := node.(*ast.ArithmeticCommand)
	if !ok {
		return nil
	}

	if cmd.Expression == nil {
		return nil
	}

	var violations []Violation

	ast.Walk(cmd.Expression, func(n ast.Node) bool {
		// Check for PrefixExpression with '$'
		if prefix, ok := n.(*ast.PrefixExpression); ok && prefix.Operator == "$" {
			if ident, ok := prefix.Right.(*ast.Identifier); ok {
				if isUserVariable(ident.Value) {
					violations = append(violations, Violation{
						KataID:  "ZC1073",
						Message: "Unnecessary use of `$` in arithmetic expressions. Use `(( var ))` instead of `(( $var ))`.",
						Line:    prefix.Token.Line,
						Column:  prefix.Token.Column,
						Level:   SeverityStyle,
					})
				}
			}
			return true
		}

		// Check for Identifier starting with '$' (if lexer emits VARIABLE)
		if ident, ok := n.(*ast.Identifier); ok {
			if len(ident.Value) > 1 && ident.Value[0] == '$' {
				varName := ident.Value[1:]
				if isUserVariable(varName) {
					violations = append(violations, Violation{
						KataID:  "ZC1073",
						Message: "Unnecessary use of `$` in arithmetic expressions. Use `(( var ))` instead of `(( $var ))`.",
						Line:    ident.Token.Line,
						Column:  ident.Token.Column,
						Level:   SeverityStyle,
					})
				}
			}
		}

		return true
	})

	return violations
}

func isUserVariable(name string) bool {
	if len(name) == 0 {
		return false
	}

	first := name[0]
	if !isAlpha(first) && first != '_' {
		return false
	}

	for i := 1; i < len(name); i++ {
		if !isAlphaNumeric(name[i]) && name[i] != '_' {
			return false
		}
	}

	return true
}

func isAlpha(b byte) bool {
	return (b >= 'a' && b <= 'z') || (b >= 'A' && b <= 'Z')
}

func isAlphaNumeric(b byte) bool {
	return isAlpha(b) || (b >= '0' && b <= '9')
}

func init() {
	kata := Kata{
		ID:    "ZC1074",
		Title: "Prefer modifiers :h/:t over dirname/basename",
		Description: "Zsh provides modifiers like `:h` (head/dirname) and `:t` (tail/basename) " +
			"that are faster and more idiomatic than spawning external commands.",
		Severity: SeverityStyle,
		Check:    checkZC1074,
	}
	RegisterKata(ast.CommandSubstitutionNode, kata)
	RegisterKata(ast.DollarParenExpressionNode, kata)
}

func checkZC1074(node ast.Node) []Violation {
	var command ast.Node

	switch n := node.(type) {
	case *ast.CommandSubstitution:
		command = n.Command
	case *ast.DollarParenExpression:
		command = n.Command
	default:
		return nil
	}

	// Check if command is "dirname" or "basename"
	if cmd, ok := command.(*ast.SimpleCommand); ok {
		cmdName := cmd.Name.String()
		if cmdName == "dirname" {
			return []Violation{{
				KataID:  "ZC1074",
				Message: "Use '${var:h}' instead of '$(dirname $var)'. Modifiers are faster and built-in.",
				Line:    node.TokenLiteralNode().Line,
				Column:  node.TokenLiteralNode().Column,
				Level:   SeverityStyle,
			}}
		}
		if cmdName == "basename" {
			return []Violation{{
				KataID:  "ZC1074",
				Message: "Use '${var:t}' instead of '$(basename $var)'. Modifiers are faster and built-in.",
				Line:    node.TokenLiteralNode().Line,
				Column:  node.TokenLiteralNode().Column,
				Level:   SeverityStyle,
			}}
		}
	}

	return nil
}

func init() {
	RegisterKata(ast.ProgramNode, Kata{
		ID:    "ZC1075",
		Title: "Quote variable expansions to prevent empty-word elision",
		Description: "An unquoted expansion whose value is empty or unset is elided " +
			"entirely, so the word vanishes from the command (`rm $file` becomes bare " +
			"`rm` when `$file` is empty). Quote scalars as `\"$var\"` and arrays as " +
			"`\"${arr[@]}\"`. In default Zsh, unlike Bash, an unquoted `$var` does not " +
			"word-split or glob unless `SH_WORD_SPLIT` or `GLOB_SUBST` is set, for " +
			"example under `emulate sh`.",
		Severity: SeverityWarning,
		Check:    checkZC1075,
	})
}

// zc1075IsAssignmentBuiltin reports whether name is a Zsh builtin that
// takes assignment words whose RHS is not glob/split-expanded.
func zc1075IsAssignmentBuiltin(name ast.Expression) bool {
	id, ok := name.(*ast.Identifier)
	if !ok {
		return false
	}
	switch id.Value {
	case "export", "local", "readonly", "integer", "float", "typeset", "declare":
		return true
	}
	return false
}

// zc1075IsAssignmentWord reports whether arg is an assignment word
// (`NAME=...`). The `=` between the name and the value is carried by a
// literal part of the concatenation — an Identifier (`FOO=`) or, more
// commonly, a StringLiteral (`FOO` + `=` + `$BAR`).
func zc1075IsAssignmentWord(arg ast.Expression) bool {
	concat, ok := arg.(*ast.ConcatenatedExpression)
	if !ok {
		return false
	}
	for _, part := range concat.Parts {
		switch p := part.(type) {
		case *ast.Identifier:
			if strings.Contains(p.Value, "=") {
				return true
			}
		case *ast.StringLiteral:
			if strings.Contains(p.Value, "=") {
				return true
			}
		}
	}
	return false
}

// zc1075IsNameByte reports whether c may appear in a parameter name.
func zc1075IsNameByte(c byte) bool {
	return c == '_' ||
		(c >= 'a' && c <= 'z') ||
		(c >= 'A' && c <= 'Z') ||
		(c >= '0' && c <= '9')
}

// zc1075IsBareExpansion reports whether v is a bare parameter expansion
// (`$name` or `$name[sub]`) with no literal tail. Only a bare expansion can
// elide to a zero-length word when its value is empty; a suffixed form like
// `$dir/foo` keeps a literal part and never elides, so quoting it changes
// nothing in default Zsh.
func zc1075IsBareExpansion(v string) bool {
	if len(v) < 2 || v[0] != '$' || !zc1075IsNameByte(v[1]) {
		return false
	}
	i := 1
	for i < len(v) && zc1075IsNameByte(v[i]) {
		i++
	}
	if i < len(v) && v[i] == '[' {
		return v[len(v)-1] == ']'
	}
	return i == len(v)
}

// zc1075HasDefaultModifier reports whether the ArrayAccess subject name
// carries a `:-`, `:=`, or `:+` value-providing modifier. Such a
// `${VAR:-word}` / `${VAR:=word}` / `${VAR:+word}` expansion supplies a
// value and so never elides to nothing — flagging it is a false
// positive on the canonical `: ${VAR:=default}` idiom. The parser folds
// the modifier into the subject identifier and truncates the `:=` / `:+`
// operand, leaving a trailing `:`. Path modifiers (`:h`, `:t`, `:r`)
// keep their letter and are intentionally not matched — they can still
// elide.
// zc1075HasSplitFlag reports whether a `${(flags)name}` flag group
// contains a word-splitting flag — `f` (lines), `s`/`0`/`z`/`w` (string,
// null, shell, word split), `@` (array), `k`/`v` (assoc keys/values),
// `p` (print escapes for s/f). Such an expansion deliberately yields
// multiple words; quoting it would collapse them, so it is not an
// elision hazard. Only the leading flag characters (before any
// `:delimiter:` section) are inspected so a delimiter's contents do not
// produce a spurious match.
func zc1075HasSplitFlag(flags string) bool {
	head := flags
	if i := strings.IndexByte(head, ':'); i >= 0 {
		head = head[:i]
	}
	return strings.ContainsAny(head, "fs0zwpkv@")
}

// zc1075HasWidthFlag reports whether flags carry a width modifier
// (`l:n:` left-pad or `r:n:` right-pad). These produce a fixed-width
// result that is never empty. The `:` argument distinguishes them from
// `(r)` (reverse), which can still be empty.
func zc1075HasWidthFlag(flags string) bool {
	i := strings.IndexByte(flags, ':')
	if i < 0 {
		return false
	}
	return strings.ContainsAny(flags[:i], "lr")
}

// zc1075HasQuoteFlag reports whether a `${(flags)name}` flag group
// carries a `q` quoting flag (`q`, `qq`, `q-`, `q+`, or a combination
// such as `Vq-`). A quoted expansion renders an empty value as a quoted
// empty string — a non-empty word — so it never elides. Only the leading
// flag characters (before any `:delimiter:` section) are inspected.
func zc1075HasQuoteFlag(flags string) bool {
	head := flags
	if i := strings.IndexByte(head, ':'); i >= 0 {
		head = head[:i]
	}
	return strings.IndexByte(head, 'q') >= 0
}

func zc1075HasDefaultModifier(left ast.Expression) bool {
	ident, ok := left.(*ast.Identifier)
	if !ok {
		return false
	}
	name := ident.Value
	if strings.HasSuffix(name, ":") {
		return true
	}
	return strings.Contains(name, ":-") ||
		strings.Contains(name, ":=") ||
		strings.Contains(name, ":+")
}

func checkZC1075(node ast.Node) []Violation {
	prog, ok := node.(*ast.Program)
	if !ok {
		return nil
	}
	arrays := make(map[string]bool)
	ast.Walk(prog, func(n ast.Node) bool {
		zc1075HarvestArrays(n, arrays)
		return true
	})
	violations := []Violation{}
	ast.Walk(prog, func(n ast.Node) bool {
		if cmd, ok := n.(*ast.SimpleCommand); ok {
			zc1075FlagCommand(cmd, arrays, &violations)
		}
		return true
	})
	return violations
}

// zc1075FlagCommand applies the elision check to one command, skipping a
// bare expansion of a variable known to hold an array (quoting `$arr` as
// `"$arr"` joins the elements; `"${arr[@]}"` is the correct form).
func zc1075FlagCommand(cmd *ast.SimpleCommand, arrays map[string]bool, violations *[]Violation) {
	isAssignBuiltin := zc1075IsAssignmentBuiltin(cmd.Name)

	for _, arg := range cmd.Arguments {
		// The RHS of an assignment word passed to an assignment builtin
		// (`export FOO=$BAR`, `local X=$Y`, `readonly`, `integer`,
		// `float`) is not subject to globbing or word splitting in Zsh,
		// so it is not a glob hazard. Skip such assignment-word args —
		// they were flagged inconsistently with the plain `foo=$BAR`
		// form, which the kata already leaves alone.
		if isAssignBuiltin && zc1075IsAssignmentWord(arg) {
			continue
		}

		// Check if argument is a simple identifier starting with $
		// or a braced expression ${...} that is NOT inside a string literal.
		// The parser might wrap these in different ways.

		// If it's a bare IdentifierNode (variable expansion), it's unquoted.
		if ident, ok := arg.(*ast.Identifier); ok {
			// A `$name` glued to the preceding word with no separating space
			// (`prefix$name`, the command-name form `_clear$fsuf`) is part of
			// a concatenation: the literal prefix keeps the word non-empty, so
			// an empty value cannot elide it. The parser splits `name$var` in
			// command position into the name plus this glued argument, so the
			// arg looks bare; the no-preceding-space flag is what marks it as a
			// concatenation tail.
			if !ident.Token.HasPrecedingSpace {
				continue
			}
			// Only a bare `$name` expansion can elide to nothing; a suffixed
			// form like `$dir/foo` keeps a literal tail and never elides.
			if zc1075IsBareExpansion(ident.Value) && !arrays[zc1075BareName(ident.Value)] {
				*violations = append(*violations, Violation{
					KataID:  "ZC1075",
					Message: "Quote `" + ident.Value + "`. An unquoted empty or unset value is elided entirely, dropping the word.",
					Line:    ident.Token.Line,
					Column:  ident.Token.Column,
					Level:   SeverityWarning,
				})
			}
		} else if aa, ok := arg.(*ast.ArrayAccess); ok {
			zc1075FlagArrayAccess(aa, arrays, violations)
		} else if _, ok := arg.(*ast.InvalidArrayAccess); ok {
			_ = ok
			// $arr[idx] - ZC1001 flags this, but it's also unquoted.
			// Let ZC1001 handle the syntax error, but ZC1075 could also flag globbing.
			// We'll skip to reduce noise.
		}

		// A concatenated expression such as `$var/foo` cannot elide: a
		// literal part keeps the word non-empty, and Zsh does not split or
		// glob the expansion by default. Nothing to flag here.
	}
}

// zc1075FlagArrayAccess flags a `${…}` expansion for elision unless it is
// a form that never produces an empty word: one the parser cannot resolve
// (Left nil), a `:?` guard, a `:-`/`:=`/`:+` default, a word-splitting
// flag, a width modifier, or a whole-array expansion of a known array.
func zc1075FlagArrayAccess(aa *ast.ArrayAccess, arrays map[string]bool, violations *[]Violation) {
	if aa.Left == nil || aa.Guarded {
		return
	}
	if zc1075HasDefaultModifier(aa.Left) {
		return
	}
	if zc1075HasSplitFlag(aa.Flags) || zc1075HasWidthFlag(aa.Flags) ||
		zc1075HasQuoteFlag(aa.Flags) {
		return
	}
	// A bare whole-array expansion `${arr}` joins under quoting; an element
	// `${arr[i]}` is a single scalar that still elides.
	if aa.Index == nil && arrays[zc1075BareName(aa.Left.String())] {
		return
	}
	msg := "Quote this expansion. An unquoted empty or unset value is elided, dropping the word."
	if aa.Index != nil {
		msg = "Quote this array element. An unquoted empty value is elided, dropping the word."
	}
	*violations = append(*violations, Violation{
		KataID:  "ZC1075",
		Message: msg,
		Line:    aa.TokenLiteralNode().Line,
		Column:  aa.TokenLiteralNode().Column,
		Level:   SeverityWarning,
	})
}

// zc1075BareName returns the leading parameter name of an expansion such
// as `$flags` or `flags`.
func zc1075BareName(value string) string {
	s := value
	if len(s) > 0 && s[0] == '$' {
		s = s[1:]
	}
	end := 0
	for end < len(s) && zc1075IsNameByte(s[end]) {
		end++
	}
	return s[:end]
}

// zc1075HarvestArrays records variables declared or assigned as arrays so
// a bare `$arr` is not flagged for elision.
func zc1075HarvestArrays(n ast.Node, arrays map[string]bool) {
	switch node := n.(type) {
	case *ast.InfixExpression:
		// `arr=(a b c)` — assignment whose right side is an array literal.
		if node.Operator != "=" {
			return
		}
		if _, ok := node.Right.(*ast.ArrayLiteral); !ok {
			return
		}
		if id, ok := node.Left.(*ast.Identifier); ok {
			arrays[zc1075BareName(id.Value)] = true
		}
	case *ast.SimpleCommand:
		zc1075HarvestArrayCmd(node, arrays)
	case *ast.DeclarationStatement:
		zc1075HarvestArrayDecl(node, arrays)
	}
}

// zc1075HarvestArrayCmd reads array names from a `local`/`typeset`/
// `declare`/`readonly` command: an `-a`/`-A` flag marks its bare name
// arguments as arrays, and a `name=(…)` argument is an array literal.
func zc1075HarvestArrayCmd(cmd *ast.SimpleCommand, arrays map[string]bool) {
	if !zc1075IsDeclName(cmd.Name) {
		return
	}
	hasArrayFlag := false
	var names []string
	for _, arg := range cmd.Arguments {
		s := arg.String()
		if strings.HasPrefix(s, "-") {
			if strings.ContainsAny(s, "aA") {
				hasArrayFlag = true
			}
			continue
		}
		if name, ok := zc1075ArrayAssignName(arg); ok {
			arrays[name] = true
			continue
		}
		// A scalar assignment `name=value` is not an array name. (`String()`
		// is unreliable for arrays here — the array node is detected above.)
		if strings.IndexByte(s, '=') > 0 {
			continue
		}
		names = append(names, s)
	}
	if hasArrayFlag {
		for _, nm := range names {
			arrays[nm] = true
		}
	}
}

// zc1075ArrayAssignName returns the name of a `name=(…)` array-literal
// assignment word. It inspects the parsed value node (an ArrayLiteral
// part) rather than the rendered text, because the renderer wraps even a
// scalar value such as `$1` in parentheses (`name=($1)`).
func zc1075ArrayAssignName(arg ast.Expression) (string, bool) {
	ce, ok := arg.(*ast.ConcatenatedExpression)
	if !ok || len(ce.Parts) < 2 {
		return "", false
	}
	id, ok := ce.Parts[0].(*ast.Identifier)
	if !ok {
		return "", false
	}
	for _, p := range ce.Parts[1:] {
		if _, ok := p.(*ast.ArrayLiteral); ok {
			return id.Value, true
		}
	}
	return "", false
}

// zc1075HarvestArrayDecl reads array names from a DeclarationStatement. A
// flagged declaration (`typeset -A m`) parses with the flag string as the
// first name; when it carries `a`/`A` the remaining names are arrays. A
// `name=(…)` assignment value is an array literal.
func zc1075HarvestArrayDecl(ds *ast.DeclarationStatement, arrays map[string]bool) {
	// `typeset arr=(a b)` — the array-literal value renders with a leading
	// `(`. A quoted scalar such as `q="(literal)"` renders with the opening
	// quote first, so it is not mistaken for an array.
	for _, a := range ds.Assignments {
		if a.Name != nil && a.Value != nil && strings.HasPrefix(a.Value.String(), "(") {
			arrays[a.Name.String()] = true
		}
	}
	// Only a flagged declaration can carry the `-a`/`-A` array flag. The
	// parser stores it as the first "name", so when that name contains
	// `a`/`A` the remaining names are arrays.
	if len(ds.Flags) == 0 {
		return
	}
	var names []string
	for _, a := range ds.Assignments {
		if a.Name != nil {
			names = append(names, a.Name.String())
		}
	}
	if len(names) > 1 && strings.ContainsAny(names[0], "aA") {
		for _, nm := range names[1:] {
			arrays[nm] = true
		}
	}
}

// zc1075IsDeclName reports whether name is a declaration builtin that can
// declare arrays.
func zc1075IsDeclName(name ast.Expression) bool {
	id, ok := name.(*ast.Identifier)
	if !ok {
		return false
	}
	switch id.Value {
	case "local", "typeset", "declare", "readonly":
		return true
	}
	return false
}

func init() {
	RegisterKata(ast.SimpleCommandNode, Kata{
		ID:    "ZC1076",
		Title: "Use `autoload -Uz` for lazy loading",
		Description: "When using `autoload`, prefer `-Uz` to ensure standard Zsh behavior (no alias expansion, zsh style). " +
			"`-U` prevents alias expansion, and `-z` ensures Zsh style autoloading.",
		Severity: SeverityStyle,
		Check:    checkZC1076,
		Fix:      fixZC1076,
	})
}

// fixZC1076 inserts ` -Uz` after the `autoload` command name. Only
// fires when neither `U` nor `z` are already present; the detector
// already gates on that. Idempotent on re-run once both flags exist.
func fixZC1076(node ast.Node, v Violation, source []byte) []FixEdit {
	cmd, ok := node.(*ast.SimpleCommand)
	if !ok {
		return nil
	}
	if cmd.Name.String() != "autoload" {
		return nil
	}
	nameOffset := LineColToByteOffset(source, v.Line, v.Column)
	if nameOffset < 0 {
		return nil
	}
	nameLen := IdentLenAt(source, nameOffset)
	if nameLen != len("autoload") {
		return nil
	}
	insert := zc1076MissingFlags(cmd)
	if insert == "" {
		return nil
	}
	insertAt := nameOffset + nameLen
	insLine, insCol := offsetLineColZC1076(source, insertAt)
	if insLine < 0 {
		return nil
	}
	return []FixEdit{{
		Line:    insLine,
		Column:  insCol,
		Length:  0,
		Replace: insert,
	}}
}

// zc1076MissingFlags returns the flags to insert after `autoload` so the
// command carries both `-U` and `-z`, adding only the absent one. It
// returns "" when both are already present, so a command that already
// has `-U` gains just ` -z` rather than a duplicate ` -Uz`.
func zc1076MissingFlags(cmd *ast.SimpleCommand) string {
	hasU, hasZ := false, false
	for _, arg := range cmd.Arguments {
		s := strings.Trim(arg.String(), "\"'")
		if !strings.HasPrefix(s, "-") {
			continue
		}
		if strings.Contains(s, "U") {
			hasU = true
		}
		if strings.Contains(s, "z") {
			hasZ = true
		}
	}
	switch {
	case !hasU && !hasZ:
		return " -Uz"
	case !hasU:
		return " -U"
	case !hasZ:
		return " -z"
	default:
		return ""
	}
}

func offsetLineColZC1076(source []byte, offset int) (int, int) {
	if offset < 0 || offset > len(source) {
		return -1, -1
	}
	line := 1
	col := 1
	for i := 0; i < offset; i++ {
		if source[i] == '\n' {
			line++
			col = 1
			continue
		}
		col++
	}
	return line, col
}

func checkZC1076(node ast.Node) []Violation {
	cmd, ok := node.(*ast.SimpleCommand)
	if !ok {
		return nil
	}

	if cmd.Name.String() != "autoload" {
		return nil
	}

	hasU := false
	hasZ := false

	for _, arg := range cmd.Arguments {
		argStr := arg.String()
		argStr = strings.Trim(argStr, "\"'")
		if strings.HasPrefix(argStr, "-") {
			if strings.Contains(argStr, "U") {
				hasU = true
			}
			if strings.Contains(argStr, "z") {
				hasZ = true
			}
		}
	}

	if !hasU || !hasZ {
		return []Violation{{
			KataID:  "ZC1076",
			Message: "Use `autoload -Uz` to ensure consistent and safe function loading.",
			Line:    cmd.TokenLiteralNode().Line,
			Column:  cmd.TokenLiteralNode().Column,
			Level:   SeverityStyle,
		}}
	}

	return nil
}

func init() {
	RegisterKata(ast.CommandSubstitutionNode, Kata{
		ID:    "ZC1077",
		Title: "Prefer `${var:u/l}` over `tr` for case conversion",
		Description: "Using `tr` in a pipeline for simple case conversion is slower than using " +
			"Zsh's built-in parameter expansion flags `:u` (upper) and `:l` (lower).",
		Severity: SeverityStyle,
		Check:    checkZC1077,
	})
	RegisterKata(ast.DollarParenExpressionNode, Kata{
		ID:    "ZC1077",
		Title: "Prefer `${var:u/l}` over `tr` for case conversion",
		Description: "Using `tr` in a pipeline for simple case conversion is slower than using " +
			"Zsh's built-in parameter expansion flags `:u` (upper) and `:l` (lower).",
		Severity: SeverityStyle,
		Check:    checkZC1077,
	})
}

func checkZC1077(node ast.Node) []Violation {
	rightCmd, ok := zc1077TrPipeline(node)
	if !ok || len(rightCmd.Arguments) < 2 {
		return nil
	}
	arg1 := rightCmd.Arguments[0].String()
	arg2 := rightCmd.Arguments[1].String()

	if zc1077IsUpperPair(arg1, arg2) {
		return zc1077Hit(node, "u", "uppercase")
	}
	if zc1077IsLowerPair(arg1, arg2) {
		return zc1077Hit(node, "l", "lowercase")
	}
	return nil
}

// zc1077TrPipeline returns the right-hand `tr` command of a `cmd | tr`
// pipeline embedded in either a backtick or `$()` substitution.
func zc1077TrPipeline(node ast.Node) (*ast.SimpleCommand, bool) {
	var command ast.Node
	switch n := node.(type) {
	case *ast.CommandSubstitution:
		command = n.Command
	case *ast.DollarParenExpression:
		command = n.Command
	default:
		return nil, false
	}
	infix, ok := command.(*ast.InfixExpression)
	if !ok || infix.Operator != "|" {
		return nil, false
	}
	rightCmd, ok := infix.Right.(*ast.SimpleCommand)
	if !ok || rightCmd.Name.String() != "tr" {
		return nil, false
	}
	return rightCmd, true
}

func zc1077IsUpperPair(a, b string) bool {
	return (checkTrPattern(a, "a-z") && checkTrPattern(b, "A-Z")) ||
		(checkTrPattern(a, "[:lower:]") && checkTrPattern(b, "[:upper:]"))
}

func zc1077IsLowerPair(a, b string) bool {
	return (checkTrPattern(a, "A-Z") && checkTrPattern(b, "a-z")) ||
		(checkTrPattern(a, "[:upper:]") && checkTrPattern(b, "[:lower:]"))
}

func zc1077Hit(node ast.Node, flag, label string) []Violation {
	return []Violation{{
		KataID:  "ZC1077",
		Message: "Use `${var:" + flag + "}` instead of `tr` for " + label + " conversion. It is faster and built-in.",
		Line:    node.TokenLiteralNode().Line,
		Column:  node.TokenLiteralNode().Column,
		Level:   SeverityStyle,
	}}
}

func checkTrPattern(arg, pattern string) bool {
	// Remove quotes
	stripped := arg
	if len(arg) >= 2 && ((arg[0] == '"' && arg[len(arg)-1] == '"') || (arg[0] == '\'' && arg[len(arg)-1] == '\'')) {
		stripped = arg[1 : len(arg)-1]
	}

	// Simple containment check - robust enough for standard patterns
	// We check if the core pattern exists
	// e.g. 'a-z' matches "a-z", 'a-z', [a-z]

	// For strictness, let's just check substring
	return stripped == pattern || stripped == "["+pattern+"]"
}

func init() {
	RegisterKata(ast.SimpleCommandNode, Kata{
		ID:    "ZC1078",
		Title: "Quote `$@` and `$*` when passing arguments",
		Description: "Unlike Bash, Zsh does not word-split `$@`/`$*` (SH_WORD_SPLIT is off by default), so element grouping is preserved. " +
			"The real difference is that unquoted `$@`/`$*` drops empty elements: with `set -- a '' c`, `$@` yields `a c` while `\"$@\"` yields `a '' c`. " +
			"Use `\"$@\"` to keep empty positional parameters, or `\"$*\"` to join all elements into a single string.",
		Severity: SeverityWarning,
		Check:    checkZC1078,
		Fix:      fixZC1078,
	})
}

// fixZC1078 wraps an unquoted `$@` / `$*` argument in double-quotes.
// Both tokens are exactly two bytes; the two-edit insertion always
// surrounds the same 2-byte run.
func fixZC1078(_ ast.Node, v Violation, source []byte) []FixEdit {
	start := LineColToByteOffset(source, v.Line, v.Column)
	if start < 0 || start+2 > len(source) {
		return nil
	}
	if source[start] != '$' || (source[start+1] != '@' && source[start+1] != '*') {
		return nil
	}
	endLine, endCol := offsetLineColZC1078(source, start+2)
	if endLine < 0 {
		return nil
	}
	return []FixEdit{
		{Line: v.Line, Column: v.Column, Length: 0, Replace: `"`},
		{Line: endLine, Column: endCol, Length: 0, Replace: `"`},
	}
}

func offsetLineColZC1078(source []byte, offset int) (int, int) {
	if offset < 0 || offset > len(source) {
		return -1, -1
	}
	line := 1
	col := 1
	for i := 0; i < offset; i++ {
		if source[i] == '\n' {
			line++
			col = 1
			continue
		}
		col++
	}
	return line, col
}

func checkZC1078(node ast.Node) []Violation {
	cmd, ok := node.(*ast.SimpleCommand)
	if !ok {
		return nil
	}

	violations := []Violation{}

	for _, arg := range cmd.Arguments {
		// Check string representation to catch various parsed forms of $@ and $*
		// unquoted $@ might be parsed as Identifier "$@" -> String() == "$@"
		// unquoted $* might be parsed as GroupedExpression -> String() == "($*)"
		// or other variations depending on parser state (e.g. PrefixExpression)

		s := arg.String()

		// Removing parens from GroupedExpression string representation for checking
		// (Note: String() adds parens for GroupedExpression)
		if len(s) >= 2 && s[0] == '(' && s[len(s)-1] == ')' {
			s = s[1 : len(s)-1]
		}

		if s == "$@" || s == "$*" {
			violations = append(violations, Violation{
				KataID:  "ZC1078",
				Message: "Unquoted " + s + " drops empty elements. Use \"" + s + "\" to preserve every positional parameter.",
				Line:    arg.TokenLiteralNode().Line,
				Column:  arg.TokenLiteralNode().Column,
				Level:   SeverityWarning,
			})
		}
	}

	return violations
}

func init() {
	RegisterKata(ast.DoubleBracketExpressionNode, Kata{
		ID:    "ZC1079",
		Title: "Quote RHS of `==` in `[[ ... ]]` to prevent pattern matching",
		Description: "Retained for compatibility. In default Zsh a variable on the " +
			"right-hand side of `==`/`!=` inside `[[ ... ]]` is matched literally; " +
			"pattern metacharacters in its value are active only with `${~var}` or " +
			"`GLOB_SUBST` (off by default, unlike Bash), so quoting the RHS is a " +
			"no-op and this rule no longer warns.",
		Severity: SeverityWarning,
		Check:    checkZC1079,
	})
}

// checkZC1079 is intentionally inert. In default Zsh a variable on the
// right-hand side of `==`/`!=`/`=` inside `[[ ... ]]` is matched
// literally: pattern metacharacters in the value are active only with
// `${~var}` or `GLOB_SUBST`, both off by default (that activation is
// Bash behavior). So quoting the RHS to "force string comparison" is a
// no-op, and `[[ ... ]]` does not elide an empty expansion. The original
// warning and its quoting autofix were Bash-isms. The kata ID is
// retained per the no-removal policy.
func checkZC1079(_ ast.Node) []Violation {
	return nil
}

func init() {
	RegisterKata(ast.ForLoopStatementNode, Kata{
		ID:    "ZC1080",
		Title: "Use `(N)` nullglob qualifier for globs in loops",
		Description: "In Zsh, if a glob matches no files, it throws an error by default. " +
			"When iterating over a glob in a `for` loop, use the `(N)` glob qualifier to allow it to match nothing (nullglob).",
		Severity: SeverityStyle,
		Check:    checkZC1080,
	})
}

func checkZC1080(node ast.Node) []Violation {
	loop, ok := node.(*ast.ForLoopStatement)
	if !ok {
		return nil
	}

	// Only check for-each loops: for i in items...
	if loop.Items == nil {
		return nil // C-style loop
	}

	violations := []Violation{}

	for _, item := range loop.Items {
		if hasGlobChars(item) {
			s := item.String()
			if !strings.Contains(s, "(N)") && !strings.Contains(s, "N") {
				violations = append(violations, Violation{
					KataID:  "ZC1080",
					Message: "Glob '" + s + "' will error if no matches found. Append `(N)` to make it nullglob.",
					Line:    item.TokenLiteralNode().Line,
					Column:  item.TokenLiteralNode().Column,
					Level:   SeverityStyle,
				})
			}
		}
	}

	return violations
}

func hasGlobChars(node ast.Node) bool {
	// Check AST nodes to see if they contain exposed glob characters (*, ?, [)
	switch n := node.(type) {
	case *ast.StringLiteral:
		// Check for unquoted glob chars in the literal
		// If parsed as StringLiteral, it might be single quoted (no glob) or simple word (glob).
		// Lexer strips quotes from Literal? No, value usually keeps them.
		val := n.Value
		if len(val) >= 2 && (val[0] == '\'' || val[0] == '"') {
			return false // Quoted strings don't glob
		}
		return strings.ContainsAny(val, "*?[]")
	case *ast.Identifier:
		// Identifiers don't glob unless they contain * (which usually makes them NOT identifiers but string/prefix)
		// But Parser might be lenient.
		return strings.ContainsAny(n.Value, "*?[]")
	case *ast.PrefixExpression:
		// *, ? prefix operators
		if n.Operator == "*" || n.Operator == "?" {
			return true
		}
		// Recursive check
		return hasGlobChars(n.Right)
	case *ast.ConcatenatedExpression:
		for _, part := range n.Parts {
			if hasGlobChars(part) {
				return true
			}
		}
		return false
	case *ast.ArrayAccess:
		return false // Array access ${...} is not a file glob
	case *ast.SimpleCommand:
		// [ char range ] is parsed as SimpleCommand sometimes?
		// No, usually Concatenated or StringLiteral if [ is treated as literal.
		// If [ is SimpleCommand name (e.g. `[` test command), it's not a glob.
	}
	return false
}

func init() {
	RegisterKata(ast.InfixExpressionNode, Kata{
		ID:    "ZC1081",
		Title: "Use `${#var}` to get string length instead of `wc -c`",
		Description: "Using `echo $var | wc -c` involves a subshell and external command overhead. " +
			"Zsh has a built-in operator `${#var}` to get the length of a string instantly.",
		Severity: SeverityStyle,
		Check:    checkZC1081,
	})
}

func checkZC1081(node ast.Node) []Violation {
	infix, ok := node.(*ast.InfixExpression)
	if !ok {
		return nil
	}

	if infix.Operator != "|" {
		return nil
	}

	// Check Right side: wc -c or wc -m
	rightCmd, ok := infix.Right.(*ast.SimpleCommand)
	if !ok || rightCmd.Name.String() != "wc" {
		return nil
	}

	isCharCount := false
	for _, arg := range rightCmd.Arguments {
		s := arg.String()
		if strings.Contains(s, "-c") || strings.Contains(s, "-m") {
			isCharCount = true
			break
		}
	}

	if !isCharCount {
		return nil
	}

	// Check Left side: echo ... or printf ...
	leftCmd, ok := infix.Left.(*ast.SimpleCommand)
	if !ok {
		return nil
	}

	cmdName := leftCmd.Name.String()
	if cmdName == "echo" || cmdName == "print" || cmdName == "printf" {
		return []Violation{{
			KataID:  "ZC1081",
			Message: "Use `${#var}` to get string length. Pipeline to `wc` is inefficient.",
			Line:    infix.TokenLiteralNode().Line,
			Column:  infix.TokenLiteralNode().Column,
			Level:   SeverityStyle,
		}}
	}

	return nil
}

func init() {
	RegisterKata(ast.InfixExpressionNode, Kata{
		ID:    "ZC1082",
		Title: "Prefer `${var//old/new}` over `sed` for simple replacements",
		Description: "Using `sed` for simple string replacement is slower than Zsh's built-in " +
			"parameter expansion. Use `${var/old/new}` (replace first) or `${var//old/new}` (replace all).",
		Severity: SeverityStyle,
		Check:    checkZC1082,
	})
}

func checkZC1082(node ast.Node) []Violation {
	infix, ok := node.(*ast.InfixExpression)
	if !ok || infix.Operator != "|" {
		return nil
	}

	// Check Right side: sed
	rightCmd, ok := infix.Right.(*ast.SimpleCommand)
	if !ok || rightCmd.Name.String() != "sed" {
		return nil
	}

	// Check Left side: echo/printf/print
	leftCmd, ok := infix.Left.(*ast.SimpleCommand)
	if !ok {
		return nil
	}
	cmdName := leftCmd.Name.String()
	if cmdName != "echo" && cmdName != "print" && cmdName != "printf" {
		return nil
	}

	// Analyze sed arguments
	for _, arg := range rightCmd.Arguments {
		argStr := arg.String()
		// Remove quotes
		argStr = strings.Trim(argStr, "\"'")

		// Look for s/old/new/ or s/old/new/g
		// Basic check: starts with s/
		if strings.HasPrefix(argStr, "s/") || strings.HasPrefix(argStr, "s|") || strings.HasPrefix(argStr, "s@") {
			// It's a substitution
			return []Violation{{
				KataID:  "ZC1082",
				Message: "Use `${var//old/new}` for string replacement. Pipeline to `sed` is inefficient.",
				Line:    infix.TokenLiteralNode().Line,
				Column:  infix.TokenLiteralNode().Column,
				Level:   SeverityStyle,
			}}
		}
	}

	return nil
}

func init() {
	RegisterKata(ast.ConcatenatedExpressionNode, Kata{
		ID:    "ZC1083",
		Title: "Quoted brace range does not expand",
		Description: "In Zsh a brace range with a parameter bound — `{1..$n}` — expands, " +
			"unlike Bash, which keeps it literal unless the bounds are literal integers. " +
			"Quoting the range suppresses brace expansion, so `\"{1..$n}\"` stays the " +
			"literal string `{1..$n}`. Drop the quotes if you intended the range to expand.",
		Severity: SeverityError,
		Check:    checkZC1083,
	})
	RegisterKata(ast.StringLiteralNode, Kata{
		ID:    "ZC1083",
		Title: "Quoted brace range does not expand",
		Description: "In Zsh a brace range with a parameter bound — `{1..$n}` — expands, " +
			"unlike Bash, which keeps it literal unless the bounds are literal integers. " +
			"Quoting the range suppresses brace expansion, so `\"{1..$n}\"` stays the " +
			"literal string `{1..$n}`. Drop the quotes if you intended the range to expand.",
		Severity: SeverityError,
		Check:    checkZC1083,
	})
}

func checkZC1083(node ast.Node) []Violation {
	if strNode, ok := node.(*ast.StringLiteral); ok {
		return zc1083CheckStringLiteral(strNode)
	}
	concat, ok := node.(*ast.ConcatenatedExpression)
	if !ok {
		return nil
	}
	return zc1083CheckConcat(concat)
}

// Keep both bounds and the optional step inside one pair of braces.
const zc1083Bound = `(?:-?\d+|\pL|-?\$(?:#?\w+(?:\[[^\]{}]+\])?|[?#$!]))`

var zc1083Range = regexp.MustCompile(`\{` + zc1083Bound + `\.\.` + zc1083Bound + `(?:\.\.` + zc1083Bound + `)?\}`)

// Treat each balanced substitution as a single bound. Using $? as the
// placeholder keeps a literal suffix separate from the parameter name.
func zc1083MaskExpansions(s string) string {
	var result strings.Builder
	start := 0
	for i := 0; i+1 < len(s); i++ {
		if s[i] == '\\' {
			i++
			continue
		}
		if s[i] != '$' || (s[i+1] != '{' && s[i+1] != '(') {
			continue
		}
		end := quotedExpansionEnd(s, i+1)
		if end < 0 {
			break
		}
		result.WriteString(s[start:i])
		result.WriteString("$?")
		start = end
		i = end - 1
	}
	if start == 0 {
		return s
	}
	result.WriteString(s[start:])
	return result.String()
}

func zc1083CheckStringLiteral(s *ast.StringLiteral) []Violation {
	v := s.Value
	if !strings.Contains(v, "..") || !strings.Contains(v, "$") {
		return nil
	}
	v = zc1083MaskExpansions(v)
	for _, pair := range zc1083Range.FindAllStringIndex(v, -1) {
		// Exclude ${...} itself and ranges whose only parameter is elsewhere.
		if pair[0] > 0 && v[pair[0]-1] == '$' {
			continue
		}
		if strings.Contains(v[pair[0]:pair[1]], "$") {
			return zc1083Hit(s)
		}
	}
	return nil
}

// zc1083CheckConcat is intentionally inert.
//
// A `{x..y}` concatenated expression with a variable bound — `{1..$n}`,
// `{$a..$b}`, `{1..$#arr}` — is the only shape this branch ever matched.
// Unlike Bash, Zsh resolves the parameter to an integer before brace
// expansion runs, so the range expands correctly. From `man zshexpn`,
// brace expansion: "An expression of the form `{n1..n2}', where n1 and
// n2 are integers, is expanded to every number between n1 and n2
// inclusive." A parameter that holds an integer is a valid bound.
// Receipt: `h=(a b c); for i in {1..$#h}; do print $i; done` prints
// `1`, `2`, `3`. The bound-cannot-be-a-variable rule is Bash-only and
// false for Zsh, so this branch has no valid trigger and never fires.
func zc1083CheckConcat(_ *ast.ConcatenatedExpression) []Violation {
	return nil
}

func zc1083Hit(node ast.Node) []Violation {
	tok := node.TokenLiteralNode()
	return []Violation{{
		KataID:  "ZC1083",
		Message: "A quoted brace range stays literal. `\"{1..$n}\"` does not expand; in Zsh the unquoted `{1..$n}` does. Drop the quotes to expand the range.",
		Line:    tok.Line,
		Column:  tok.Column,
		Level:   SeverityError,
	}}
}

func init() {
	RegisterKata(ast.SimpleCommandNode, Kata{
		ID:    "ZC1084",
		Title: "Quote globs in `find` commands",
		Description: "Unquoted globs in `find` commands are expanded by the shell before `find` runs. " +
			"If files match, `find` receives the list of files instead of the pattern. " +
			"Quote arguments to `-name`, `-path`, etc.",
		Severity: SeverityWarning,
		Check:    checkZC1084,
		Fix:      fixZC1084,
	})
}

// fixZC1084 wraps an unquoted `find` glob argument in single-quotes
// so the shell passes the pattern through verbatim. The violation
// column already points at the pattern arg start. Span scanning
// respects `[…]` / `{…}` so character classes and alternations
// stay whole.
func fixZC1084(_ ast.Node, v Violation, source []byte) []FixEdit {
	start := LineColToByteOffset(source, v.Line, v.Column)
	if start < 0 || start >= len(source) {
		return nil
	}
	argLen := unquotedArgLen(source, start)
	if argLen == 0 {
		return nil
	}
	endLine, endCol := offsetLineColZC1084(source, start+argLen)
	if endLine < 0 {
		return nil
	}
	return []FixEdit{
		{Line: v.Line, Column: v.Column, Length: 0, Replace: `'`},
		{Line: endLine, Column: endCol, Length: 0, Replace: `'`},
	}
}

func offsetLineColZC1084(source []byte, offset int) (int, int) {
	if offset < 0 || offset > len(source) {
		return -1, -1
	}
	line := 1
	col := 1
	for i := 0; i < offset; i++ {
		if source[i] == '\n' {
			line++
			col = 1
			continue
		}
		col++
	}
	return line, col
}

func checkZC1084(node ast.Node) []Violation {
	cmd, ok := node.(*ast.SimpleCommand)
	if !ok {
		return nil
	}
	cmdName := cmd.Name.String()
	if cmdName != "find" && cmdName != "gfind" {
		return nil
	}
	violations := []Violation{}
	for i := 0; i < len(cmd.Arguments); i++ {
		arg := cmd.Arguments[i]
		if v, hit := zc1084MergedFlagBracketViolation(arg); hit {
			violations = append(violations, v)
			continue
		}
		flag := getFlagName(arg)
		if !isFindGlobFlag(flag) {
			continue
		}
		if i+1 >= len(cmd.Arguments) {
			break
		}
		patternArg := cmd.Arguments[i+1]
		i++

		if isUnquotedGlob(patternArg) {
			violations = append(violations, Violation{
				KataID:  "ZC1084",
				Message: "Quote globs in `find` commands. `" + cleanString(patternArg.String()) + "` is subject to shell expansion.",
				Line:    patternArg.TokenLiteralNode().Line,
				Column:  patternArg.TokenLiteralNode().Column,
				Level:   SeverityWarning,
			})
		}
	}
	return violations
}

// zc1084MergedFlagBracketViolation handles the merged form
// `-name[...]` where the lexer's IndexExpression consumed the
// unquoted bracket. Returns (violation, true) when a violation
// applies to the concat node.
func zc1084MergedFlagBracketViolation(arg ast.Expression) (Violation, bool) {
	concat, ok := arg.(*ast.ConcatenatedExpression)
	if !ok {
		return Violation{}, false
	}
	prefix := ""
	for _, part := range concat.Parts {
		if v, hit := zc1084PartTriggers(part, prefix, arg); hit {
			return v, true
		}
		prefix += cleanString(part.String())
	}
	return Violation{}, false
}

func zc1084PartTriggers(part ast.Expression, prefix string, arg ast.Expression) (Violation, bool) {
	if str, ok := part.(*ast.StringLiteral); ok {
		if str.Value == "[" && str.Token.Type != token.STRING && isFindGlobFlag(prefix) {
			return Violation{
				KataID:  "ZC1084",
				Message: "Quote globs in `find` commands. `" + cleanString(arg.String()) + "` contains unquoted brackets.",
				Line:    str.Token.Line,
				Column:  str.Token.Column,
				Level:   SeverityWarning,
			}, true
		}
		return Violation{}, false
	}
	if idx, ok := part.(*ast.IndexExpression); ok {
		candidate := prefix + cleanString(idx.Left.String())
		if isFindGlobFlag(candidate) {
			return Violation{
				KataID:  "ZC1084",
				Message: "Quote globs in `find` commands. `" + cleanString(arg.String()) + "` contains unquoted brackets.",
				Line:    idx.Token.Line,
				Column:  idx.Token.Column,
				Level:   SeverityWarning,
			}, true
		}
	}
	return Violation{}, false
}

func isFindGlobFlag(f string) bool {
	switch f {
	case "-name", "-iname", "-path", "-ipath", "-wholename", "-iwholename", "-lname", "-ilname":
		return true
	}
	return false
}

func cleanString(s string) string {
	// Remove all outer parens added by AST String() methods
	for len(s) >= 2 && s[0] == '(' && s[len(s)-1] == ')' {
		s = s[1 : len(s)-1]
	}
	return s
}

func getFlagName(node ast.Node) string {
	// -name parsed as PrefixExpression (- name)
	if prefix, ok := node.(*ast.PrefixExpression); ok {
		if prefix.Operator == "-" {
			return "-" + prefix.Right.String()
		}
	}
	// -name parsed as StringLiteral (if quoted or simple)
	// or ConcatenatedExpression
	s := node.String()
	s = cleanString(s)
	return s
}

func isUnquotedGlob(node ast.Expression) bool {
	switch n := node.(type) {
	case *ast.SimpleCommand:
		return n.Name.String() == "["
	case *ast.IndexExpression:
		return true
	case *ast.StringLiteral:
		return isUnquotedGlobString(n)
	case *ast.ConcatenatedExpression:
		return isUnquotedGlobConcat(n)
	case *ast.PrefixExpression:
		return n.Operator == "*" || n.Operator == "?"
	}
	return false
}

func isUnquotedGlobString(s *ast.StringLiteral) bool {
	tok := s.TokenLiteralNode()
	if tok.Type == token.STRING {
		return false
	}
	return isGlobToken(tok)
}

func isUnquotedGlobConcat(concat *ast.ConcatenatedExpression) bool {
	escaped := false
	for _, part := range concat.Parts {
		hit, nextEscaped := isUnquotedGlobConcatPart(part, escaped)
		if hit {
			return true
		}
		escaped = nextEscaped
	}
	return false
}

// isUnquotedGlobConcatPart returns (matched, escapedNext). matched signals
// the concat overall is an unquoted glob; escapedNext propagates the
// backslash-escape state to the next part.
func isUnquotedGlobConcatPart(part ast.Expression, escaped bool) (bool, bool) {
	switch n := part.(type) {
	case *ast.StringLiteral:
		tok := n.TokenLiteralNode()
		if escaped {
			return false, false
		}
		if tok.Literal == "\\" {
			return false, true
		}
		return isGlobToken(tok), false
	case *ast.SimpleCommand:
		return n.Name.String() == "[", false
	case *ast.PrefixExpression:
		if escaped {
			return false, false
		}
		return n.Operator == "*" || n.Operator == "?", false
	}
	return false, false
}

func isGlobToken(tok token.Token) bool {
	if tok.Type == token.ASTERISK { // *
		return true
	}
	if (tok.Type == token.ILLEGAL && tok.Literal == "?") || tok.Type == token.QUESTION { // ?
		return true
	}
	if tok.Type == token.LBRACKET { // [
		return true
	}
	return false
}

func init() {
	RegisterKata(ast.ForLoopStatementNode, Kata{
		ID:    "ZC1085",
		Title: "Quote variable expansions in `for` loops",
		Description: "Retained for compatibility. In native Zsh an unquoted " +
			"variable expansion in a `for` word list does not word-split " +
			"(`SH_WORD_SPLIT` is off by default), and quoting an array collapses " +
			"it into one word — `for x in $arr` is the correct element-iteration " +
			"idiom, so this rule no longer warns.",
		Severity: SeverityWarning,
		Check:    checkZC1085,
	})
}

// checkZC1085 is intentionally inert. The original rule warned that an
// unquoted variable expansion in a `for` word list "splits on IFS" and
// its autofix wrapped the expansion in quotes. Both are wrong for native
// Zsh: parameter expansions do not word-split unless `SH_WORD_SPLIT` is
// set, and quoting an array collapses it into a single word. `for x in
// $arr` is the correct element-iteration idiom, so warning on it (and the
// quoting autofix) corrupted valid code.
func checkZC1085(_ ast.Node) []Violation {
	return nil
}

func init() {
	RegisterKata(ast.FunctionDefinitionNode, Kata{
		ID:    "ZC1086",
		Title: "Prefer `func() { ... }` over `function func { ... }`",
		Description: "The `function` keyword is optional in Zsh and non-standard in POSIX sh. " +
			"Using `func() { ... }` is more portable and consistent.",
		Severity: SeverityStyle,
		Check:    checkZC1086,
		Fix:      fixZC1086,
	})
	RegisterKata(ast.FunctionLiteralNode, Kata{
		ID:    "ZC1086",
		Title: "Prefer `func() { ... }` over `function func { ... }`",
		Description: "The `function` keyword is optional in Zsh and non-standard in POSIX sh. " +
			"Using `func() { ... }` is more portable and consistent.",
		Severity: SeverityStyle,
		Check:    checkZC1086,
		Fix:      fixZC1086,
	})
}

// fixZC1086 rewrites `function name [()] { body }` to the portable
// `name() { body }` form. Deletes the `function ` prefix and, when
// the source doesn't already carry `()` after the name, inserts it.
func fixZC1086(node ast.Node, v Violation, source []byte) []FixEdit {
	name, ok := zc1086FunctionName(node)
	if !ok || name == "" {
		return nil
	}
	kwOffset, ok := zc1086KeywordOffset(source, v)
	if !ok {
		return nil
	}
	nameStart, ok := zc1086NameStart(source, kwOffset, name)
	if !ok {
		return nil
	}
	// Bail when the source name continues past the parsed identifier — a
	// concatenated or parameter-expanded name such as
	// `name"${1:-}"() { ... }`. The parser captures only the leading
	// identifier, so inserting `()` after it would split the real name
	// and silently define a different function.
	if after := nameStart + len(name); after < len(source) {
		switch source[after] {
		case ' ', '\t', '\n', '\r', '(':
		default:
			return nil
		}
	}
	edits := []FixEdit{{
		Line:    v.Line,
		Column:  v.Column,
		Length:  nameStart - kwOffset,
		Replace: "",
	}}
	if extra := zc1086MaybeAppendParens(source, nameStart+len(name)); extra != nil {
		edits = append(edits, *extra)
	}
	return edits
}

func zc1086FunctionName(node ast.Node) (string, bool) {
	switch n := node.(type) {
	case *ast.FunctionLiteral:
		if n.TokenLiteral() != "function" || n.Name == nil {
			return "", false
		}
		return n.Name.Value, true
	case *ast.FunctionDefinition:
		if n.TokenLiteral() != "function" || n.Name == nil {
			return "", false
		}
		return n.Name.Value, true
	}
	return "", false
}

func zc1086KeywordOffset(source []byte, v Violation) (int, bool) {
	off := LineColToByteOffset(source, v.Line, v.Column)
	if off < 0 || off+len("function ") > len(source) {
		return 0, false
	}
	if string(source[off:off+len("function")]) != "function" {
		return 0, false
	}
	return off, true
}

func zc1086NameStart(source []byte, kwOffset int, name string) (int, bool) {
	i := kwOffset + len("function")
	for i < len(source) && (source[i] == ' ' || source[i] == '\t') {
		i++
	}
	if i+len(name) > len(source) || string(source[i:i+len(name)]) != name {
		return 0, false
	}
	return i, true
}

func zc1086MaybeAppendParens(source []byte, after int) *FixEdit {
	j := after
	for j < len(source) && (source[j] == ' ' || source[j] == '\t') {
		j++
	}
	if j < len(source) && source[j] == '(' {
		return nil
	}
	line, col := offsetLineColZC1086(source, after)
	if line < 0 {
		return nil
	}
	return &FixEdit{Line: line, Column: col, Length: 0, Replace: "()"}
}

func offsetLineColZC1086(source []byte, offset int) (int, int) {
	if offset < 0 || offset > len(source) {
		return -1, -1
	}
	line := 1
	col := 1
	for i := 0; i < offset; i++ {
		if source[i] == '\n' {
			line++
			col = 1
			continue
		}
		col++
	}
	return line, col
}

func checkZC1086(node ast.Node) []Violation {
	// Case 1: function my_func { ... } -> Parsed as FunctionLiteralNode
	if funcLit, ok := node.(*ast.FunctionLiteral); ok {
		if funcLit.TokenLiteral() == "function" {
			return []Violation{
				{
					KataID:  "ZC1086",
					Message: "Prefer `func() { ... }` over `function func { ... }` for portability and consistency.",
					Line:    funcLit.TokenLiteralNode().Line,
					Column:  funcLit.TokenLiteralNode().Column,
					Level:   SeverityStyle,
				},
			}
		}
	}

	// Case 2: my_func() { ... } -> Parsed as FunctionDefinitionNode
	if funcDef, ok := node.(*ast.FunctionDefinition); ok {
		if funcDef.TokenLiteral() == "function" {
			return []Violation{
				{
					KataID:  "ZC1086",
					Message: "Prefer `func() { ... }` over `function func { ... }` for portability and consistency.",
					Line:    funcDef.TokenLiteralNode().Line,
					Column:  funcDef.TokenLiteralNode().Column,
					Level:   SeverityStyle,
				},
			}
		}
	}

	return nil
}

func init() {
	// Register for SimpleCommand (to check args)
	RegisterKata(ast.SimpleCommandNode, Kata{
		ID:    "ZC1087",
		Title: "Output redirection overwrites input file",
		Description: "Redirecting output to a file that is also being read as input causes the file to be truncated before it is read. " +
			"Use a temporary file or `sponge`.",
		Severity: SeverityError,
		Check:    checkZC1087,
	})
	// Register for Pipeline (|) to detect clobbering across pipe
	RegisterKata(ast.InfixExpressionNode, Kata{
		ID:    "ZC1087",
		Title: "Output redirection overwrites input file",
		Description: "Redirecting output to a file that is also being read as input causes the file to be truncated before it is read. " +
			"Use a temporary file or `sponge`.",
		Severity: SeverityError,
		Check:    checkZC1087,
	})
}

func checkZC1087(node ast.Node) []Violation {
	// Case 1: SimpleCommand (checking args for > file)
	if cmd, ok := node.(*ast.SimpleCommand); ok {
		inputs := collectInputs(cmd)
		outputs := collectOutputs(cmd)

		for _, output := range outputs {
			for _, input := range inputs {
				if input == output {
					return []Violation{
						{
							KataID:  "ZC1087",
							Message: "Output redirection overwrites input file `" + output + "`. The file is truncated before reading.",
							Line:    cmd.TokenLiteralNode().Line,
							Column:  cmd.TokenLiteralNode().Column,
							Level:   SeverityError,
						},
					}
				}
			}
		}
		return nil
	}

	// Case 2: Pipeline (cmd1 | cmd2)
	if infix, ok := node.(*ast.InfixExpression); ok {
		if infix.Operator != "|" {
			return nil
		}

		// Left side inputs
		inputs := collectInputs(infix.Left)
		// Right side outputs
		outputs := collectOutputs(infix.Right)

		for _, output := range outputs {
			for _, input := range inputs {
				if input == output {
					return []Violation{
						{
							KataID:  "ZC1087",
							Message: "Output redirection overwrites input file `" + output + "`. The file is truncated before reading.",
							Line:    infix.TokenLiteralNode().Line,
							Column:  infix.TokenLiteralNode().Column,
							Level:   SeverityError,
						},
					}
				}
			}
		}
	}

	return nil
}

func collectInputs(node ast.Node) []string {
	var inputs []string

	ast.Walk(node, func(n ast.Node) bool {
		if n == nil {
			return true
		}

		if cmd, ok := n.(*ast.SimpleCommand); ok {
			for i := 0; i < len(cmd.Arguments); i++ {
				arg := cmd.Arguments[i].String()
				switch arg {
				case "<":
					if i+1 < len(cmd.Arguments) {
						inputs = append(inputs, cmd.Arguments[i+1].String())
						i++
					}
				case ">", ">>", ">|", "&>":
					// Skip output redirection
					i++
				default:
					// Assume args are inputs unless they are flags
					if len(arg) > 0 && arg[0] != '-' {
						inputs = append(inputs, arg)
					}
				}
			}
		}
		return true
	})

	return inputs
}

func collectOutputs(node ast.Node) []string {
	var outputs []string
	ast.Walk(node, func(n ast.Node) bool {
		if n == nil {
			return true
		}
		if cmd, ok := n.(*ast.SimpleCommand); ok {
			for i := 0; i < len(cmd.Arguments); i++ {
				arg := cmd.Arguments[i].String()
				// Only output redirection that truncates: > or >|
				// Ignore append >>, &>>, etc. unless we want to catch clobbering there too?
				// Kata description says "truncated". >> does not truncate.
				if arg == ">" || arg == ">|" {
					if i+1 < len(cmd.Arguments) {
						outputs = append(outputs, cmd.Arguments[i+1].String())
						i++
					}
				} else if arg == ">>" || arg == "&>" || arg == "&>>" {
					// Skip operator and file
					i++
				}
			}
		}
		return true
	})
	return outputs
}

func init() {
	RegisterKata(ast.ProgramNode, Kata{
		ID:    "ZC1088",
		Title: "Subshell isolates state changes",
		Description: "Commands inside `( ... )` run in a subshell. " +
			"State changes like `cd`, `export`, or variable assignments are lost when the subshell exits. " +
			"Use `{ ... }` for grouping if you want to preserve state changes.",
		Severity: SeverityWarning,
		Check:    checkZC1088,
	})
}

func checkZC1088(node ast.Node) []Violation {
	// We perform a context-aware traversal from the root
	v := &zc1088Visitor{violations: []Violation{}}
	v.traverse(node, false)
	return v.violations
}

type zc1088Visitor struct {
	violations []Violation
}

func (v *zc1088Visitor) traverse(node ast.Node, expectsStatus bool) {
	if node == nil || isTypedNilNode(node) {
		return
	}
	switch n := node.(type) {
	case *ast.Program:
		for _, stmt := range n.Statements {
			v.traverse(stmt, false)
		}
	case *ast.Subshell:
		if !expectsStatus {
			v.checkSubshell(n)
		}
		v.traverse(n.Command, false)
	case *ast.BlockStatement:
		v.traverseBlock(n, expectsStatus)
	case *ast.IfStatement:
		v.traverse(n.Condition, true)
		v.traverse(n.Consequence, false)
		v.traverse(n.Alternative, false)
	case *ast.WhileLoopStatement:
		v.traverse(n.Condition, true)
		v.traverse(n.Body, false)
	case *ast.ExpressionStatement:
		v.traverse(n.Expression, expectsStatus)
	case *ast.InfixExpression:
		v.traverseInfix(n)
	case *ast.PrefixExpression:
		v.traverse(n.Right, n.Operator == "!")
	case *ast.GroupedExpression:
		if !expectsStatus {
			v.checkGroupedExpression(n)
		}
		v.traverse(n.Expression, false)
	}
}

func (v *zc1088Visitor) traverseBlock(n *ast.BlockStatement, expectsStatus bool) {
	for i, stmt := range n.Statements {
		isLast := i == len(n.Statements)-1
		v.traverse(stmt, expectsStatus && isLast)
	}
}

func (v *zc1088Visitor) traverseInfix(n *ast.InfixExpression) {
	statusContext := n.Operator == "&&" || n.Operator == "||"
	v.traverse(n.Left, statusContext)
	v.traverse(n.Right, statusContext)
}

// isTypedNilNode reports whether node is a typed-nil interface holding
// one of the AST shapes the zc1088 visitor recurses through. Each
// concrete type may be passed in as a nil pointer (parser optional
// bodies); the type-assertion idiom catches it before child fields
// are accessed.
func isTypedNilNode(node ast.Node) bool {
	switch n := node.(type) {
	case *ast.Program:
		return n == nil
	case *ast.Subshell:
		return n == nil
	case *ast.BlockStatement:
		return n == nil
	case *ast.IfStatement:
		return n == nil
	case *ast.WhileLoopStatement:
		return n == nil
	case *ast.ExpressionStatement:
		return n == nil
	case *ast.InfixExpression:
		return n == nil
	case *ast.PrefixExpression:
		return n == nil
	case *ast.GroupedExpression:
		return n == nil
	}
	return false
}

func (v *zc1088Visitor) checkSubshell(sub *ast.Subshell) {
	if v.isStateChangeOnly(sub.Command) {
		v.violations = append(v.violations, Violation{
			KataID:  "ZC1088",
			Message: "Subshell `( ... )` isolates state changes. The changes (e.g. `cd`, variable assignment) will be lost. Use `{ ... }` to preserve them, or add commands that use the changed state.",
			Line:    sub.TokenLiteralNode().Line,
			Column:  sub.TokenLiteralNode().Column,
			Level:   SeverityWarning,
		})
	}
}

func (v *zc1088Visitor) checkGroupedExpression(group *ast.GroupedExpression) {
	// Similar logic for GroupedExpression if it wraps state changes
	// But GroupedExpression wraps Expression.
	// SimpleCommand is Expression.
	if v.isStateChangeOnly(group.Expression) {
		v.violations = append(v.violations, Violation{
			KataID:  "ZC1088",
			Message: "Subshell `( ... )` isolates state changes. The changes (e.g. `cd`, variable assignment) will be lost. Use `{ ... }` to preserve them, or add commands that use the changed state.",
			Line:    group.TokenLiteralNode().Line,
			Column:  group.TokenLiteralNode().Column,
			Level:   SeverityWarning,
		})
	}
}

func (v *zc1088Visitor) isStateChangeOnly(node ast.Node) bool {
	hasStateChange := false
	hasSideEffect := false

	ast.Walk(node, func(n ast.Node) bool {
		if n == nil || n == node {
			return true
		}

		if hasSideEffect {
			return false
		} // Optimization

		if cmd, ok := n.(*ast.SimpleCommand); ok {
			name := cmd.Name.String()
			if isStateChanger(name) {
				hasStateChange = true
			} else {
				hasSideEffect = true
			}
		} else if infix, ok := n.(*ast.InfixExpression); ok {
			if infix.Operator == "=" {
				hasStateChange = true
			}
			// e.g. a && b. If a is state change, b might be side effect.
			// We just traverse.
		} else if _, ok := n.(*ast.IfStatement); ok {
			hasSideEffect = true
		} else if _, ok := n.(*ast.ForLoopStatement); ok {
			hasSideEffect = true
		} else if _, ok := n.(*ast.WhileLoopStatement); ok {
			hasSideEffect = true
		}
		return true
	})

	return hasStateChange && !hasSideEffect
}

func isStateChanger(name string) bool {
	switch name {
	case "cd", "export", "unset", "alias", "unalias", "declare", "typeset", "local", "shift":
		return true
	}
	return false
}

func init() {
	RegisterKata(ast.SimpleCommandNode, Kata{
		ID:    "ZC1089",
		Title: "Redirection order matters (`2>&1 > file`)",
		Description: "Redirecting stderr to stdout (`2>&1`) before redirecting stdout to a file (`> file`) " +
			"means stderr goes to the *original* stdout (usually tty), not the file. " +
			"Use `> file 2>&1` or `&> file` to redirect both.",
		Severity: SeverityError,
		Check:    checkZC1089,
	})
}

func checkZC1089(node ast.Node) []Violation {
	cmd, ok := node.(*ast.SimpleCommand)
	if !ok {
		return nil
	}

	idx2to1 := -1
	idxRedirect := -1
	var redirectArg ast.Expression

	for i, arg := range cmd.Arguments {
		s := arg.String()
		if s == "2>&1" {
			if idx2to1 == -1 {
				idx2to1 = i
			}
		} else if s == ">" || s == ">>" {
			// Found redirection operator
			if idxRedirect == -1 {
				idxRedirect = i
				redirectArg = arg
			}
		}
	}

	if idx2to1 != -1 && idxRedirect != -1 && idx2to1 < idxRedirect {
		return []Violation{
			{
				KataID:  "ZC1089",
				Message: "Redirection order matters. `2>&1 > file` does not redirect stderr to file. Use `> file 2>&1` instead.",
				Line:    redirectArg.TokenLiteralNode().Line,
				Column:  redirectArg.TokenLiteralNode().Column,
				Level:   SeverityError,
			},
		}
	}

	return nil
}

func init() {
	RegisterKata(ast.DoubleBracketExpressionNode, Kata{
		ID:    "ZC1090",
		Title: "Quoted regex pattern in `=~`",
		Description: "Retained for compatibility. Unlike Bash, Zsh takes the right " +
			"side of `=~` as a regular expression regardless of quoting, so " +
			"`[[ $x =~ \"^[0-9]+$\" ]]` still matches as a regex. Quoting is in " +
			"fact idiomatic — it protects regex metacharacters from globbing and " +
			"word splitting — so this rule no longer warns.",
		Severity: SeverityWarning,
		Check:    checkZC1090,
	})
}

// checkZC1090 is intentionally inert. In Zsh the right-hand side of
// `=~` is a regular expression regardless of quoting (unlike Bash,
// where a quoted RHS matches literally), so a quoted regex still works.
// The original warning ported the Bash rule, and its "remove quotes"
// advice broke regexes containing spaces or `[[`-significant characters
// with a `condition expected` syntax error. The kata ID is retained
// per the no-removal policy.
func checkZC1090(_ ast.Node) []Violation {
	return nil
}

func init() {
	RegisterKata(ast.DoubleBracketExpressionNode, Kata{
		ID:    "ZC1091",
		Title: "Use `((...))` for arithmetic comparisons in `[[...]]`",
		Description: "The `[[ ... ]]` construct is primarily for string comparisons and file tests. " +
			"For arithmetic comparisons (`-eq`, `-lt`, etc.), use the dedicated arithmetic context `(( ... ))`. " +
			"It is cleaner and strictly numeric.",
		Severity: SeverityStyle,
		Check:    checkZC1091,
		Fix:      fixZC1091,
	})
}

// fixZC1091 rewrites a bracket conditional that uses dashed
// comparison operators into arithmetic form. Example:
// `[[ x -lt 10 ]]` → `(( x < 10 ))`. Only fires when exactly one
// recognised operator appears inside the brackets to keep the
// rewrite unambiguous.
func fixZC1091(node ast.Node, _ Violation, source []byte) []FixEdit {
	dbe, ok := node.(*ast.DoubleBracketExpression)
	if !ok {
		return nil
	}
	openOff, openLine, openCol, ok := zc1091OpenBracket(source, dbe)
	if !ok {
		return nil
	}
	closeOff := findDoubleBracketClose(source, openOff+2)
	if closeOff < 0 {
		return nil
	}
	infix, ok := zc1091SingleArithOp(dbe)
	if !ok {
		return nil
	}
	closeLine, closeCol := offsetLineColZC1091(source, closeOff)
	if closeLine < 0 {
		return nil
	}
	return []FixEdit{
		{Line: openLine, Column: openCol, Length: 2, Replace: "(("},
		{Line: infix.Token.Line, Column: infix.Token.Column, Length: len(infix.Operator), Replace: arithCmpReplacements[infix.Operator]},
		{Line: closeLine, Column: closeCol, Length: 2, Replace: "))"},
	}
}

func zc1091OpenBracket(source []byte, dbe *ast.DoubleBracketExpression) (off, line, col int, ok bool) {
	line = dbe.Token.Line
	col = dbe.Token.Column
	off = LineColToByteOffset(source, line, col)
	if off < 0 {
		return 0, 0, 0, false
	}
	if off > 0 && source[off] == '[' && source[off-1] == '[' {
		off--
		col--
	}
	if off+2 > len(source) || source[off] != '[' || source[off+1] != '[' {
		return 0, 0, 0, false
	}
	return off, line, col, true
}

func zc1091SingleArithOp(dbe *ast.DoubleBracketExpression) (*ast.InfixExpression, bool) {
	var found *ast.InfixExpression
	for _, el := range dbe.Elements {
		infix, ok := el.(*ast.InfixExpression)
		if !ok {
			continue
		}
		if _, hit := arithCmpReplacements[infix.Operator]; !hit {
			continue
		}
		if found != nil {
			return nil, false
		}
		found = infix
	}
	return found, found != nil
}

// findDoubleBracketClose scans source for the matching `]]` that
// closes the `[[` just before `start`. Honours `[…]` nesting so
// character classes like `[:alnum:]` don't trip the scan.
func findDoubleBracketClose(source []byte, start int) int {
	depth := 0
	for i := start; i < len(source)-1; i++ {
		switch source[i] {
		case '\\':
			i++
		case '[':
			depth++
		case ']':
			if depth > 0 {
				depth--
				continue
			}
			if source[i+1] == ']' {
				return i
			}
		}
	}
	return -1
}

func offsetLineColZC1091(source []byte, offset int) (int, int) {
	if offset < 0 || offset > len(source) {
		return -1, -1
	}
	line := 1
	col := 1
	for i := 0; i < offset; i++ {
		if source[i] == '\n' {
			line++
			col = 1
			continue
		}
		col++
	}
	return line, col
}

func checkZC1091(node ast.Node) []Violation {
	dbe, ok := node.(*ast.DoubleBracketExpression)
	if !ok {
		return nil
	}

	var violations []Violation

	visitor := func(n ast.Node) bool {
		if infix, ok := n.(*ast.InfixExpression); ok {
			switch infix.Operator {
			case "-eq", "-ne", "-lt", "-le", "-gt", "-ge":
				violations = append(violations, Violation{
					KataID:  "ZC1091",
					Message: "Use `(( ... ))` for arithmetic comparisons. e.g. `(( a < b ))` instead of `[[ a -lt b ]]`.",
					Line:    infix.TokenLiteralNode().Line,
					Column:  infix.TokenLiteralNode().Column,
					Level:   SeverityStyle,
				})
			}
		}
		return true
	}

	for _, expr := range dbe.Elements {
		ast.Walk(expr, visitor)
	}

	return violations
}

func init() {
	RegisterKata(ast.SimpleCommandNode, Kata{
		ID:    "ZC1092",
		Title: "Prefer `print` or `printf` over `echo` in Zsh",
		Description: "In Zsh, `echo` behavior can vary significantly based on options like `BSD_ECHO`. " +
			"`print` is a builtin with consistent behavior and more features. " +
			"For formatted output, `printf` is preferred.",
		Severity: SeverityWarning,
		Check:    checkZC1092,
		Fix:      fixZC1092,
	})
}

// fixZC1092 rewrites plain `echo ARGS...` -> `print -r -- ARGS...`.
// Only the no-flag form is auto-fixed. When the first argument starts
// with `-` the command is using BSD-style flags (-n / -e / -E) whose
// translation to print differs per flag and is deferred to human
// review. The replacement covers only the command name — arguments
// stay byte-identical so quoting and expansions are preserved.
func fixZC1092(node ast.Node, v Violation, source []byte) []FixEdit {
	cmd, ok := node.(*ast.SimpleCommand)
	if !ok {
		return nil
	}
	if cmd.Name == nil || cmd.Name.String() != "echo" {
		return nil
	}
	// Skip the flagged forms; print's flag semantics differ.
	if len(cmd.Arguments) > 0 {
		if first := cmd.Arguments[0].String(); len(first) > 0 && first[0] == '-' {
			return nil
		}
	}
	return []FixEdit{{
		Line:    v.Line,
		Column:  v.Column,
		Length:  len("echo"),
		Replace: "print -r --",
	}}
}

func checkZC1092(node ast.Node) []Violation {
	cmd, ok := node.(*ast.SimpleCommand)
	if !ok {
		return nil
	}

	// The `echo` → `print` advice is consolidated under ZC1037
	// (`print -r --`, the canonical Zsh replacement carrying the
	// auto-fix). ZC1092's generic "prefer print" Warning fired on every
	// `echo` on top of ZC1037/ZC1030 — a redundant second/third finding
	// with the same intent. Defer entirely; the auto-fix lives on ZC1037.
	_ = cmd
	return nil
}

// Issue #341: ZC1093 fires on the same input as the canonical
// ZC1038 with overlapping advice. Stubbed to a no-op so legacy
// `disabled_katas` lists keep parsing; the detection now lives in
// ZC1038.

func init() {
	RegisterKata(ast.SimpleCommandNode, Kata{
		ID:          "ZC1093",
		Title:       "Superseded by ZC1038 — retired duplicate",
		Severity:    SeverityStyle,
		Description: "Retained as a no-op stub so legacy `.zshellcheckrc` files that disable this ID keep parsing. See https://github.com/afadesigns/zshellcheck/issues/341 for context; the canonical detection lives in ZC1038.",
		Check:       checkZC1093,
	})
}

func checkZC1093(ast.Node) []Violation {
	return nil
}

func init() {
	zc1094Kata := Kata{
		ID:    "ZC1094",
		Title: "Use parameter expansion instead of `sed` for simple substitutions",
		Description: "For simple string substitutions on a single variable, use Zsh parameter expansion " +
			"`${var//pattern/replacement}` instead of feeding `sed` from `echo $var` or a `<<< $var` " +
			"here-string. It avoids spawning an external process. A `sed` reading a multi-line pipe " +
			"stream is not flagged — there is no variable for the expansion to operate on.",
		Severity: SeverityStyle,
		Check:    checkZC1094,
	}
	RegisterKata(ast.SimpleCommandNode, zc1094Kata)
	zc1094PipeKata := zc1094Kata
	zc1094PipeKata.Check = checkZC1094Pipe
	RegisterKata(ast.InfixExpressionNode, zc1094PipeKata)
}

// checkZC1094 fires only when `sed` reads from a single variable via a
// here-string (`sed 's/…/…/' <<< $var`). In that case `${var//pat/rep}`
// can replace the external process. A bare `sed 's/…/…/'` reading from a
// pipe stream (`git branch | sed …`) has no variable to expand, so the
// parameter-expansion rewrite is impossible — that case is intentionally
// not flagged here. The `echo $var | sed …` pipeline form is handled by
// checkZC1094Pipe on the pipe node.
func checkZC1094(node ast.Node) []Violation {
	cmd, ok := node.(*ast.SimpleCommand)
	if !ok || CommandIdentifier(cmd) != "sed" {
		return nil
	}
	if !zc1094HereStringVar(cmd) {
		return nil
	}
	return []Violation{zc1094Violation(cmd.Token.Line, cmd.Token.Column)}
}

// checkZC1094Pipe fires on `echo $var | sed 's/…/…/'` and
// `print $var | sed 's/…/…/'`, where the sole upstream of the pipe is a
// single variable that `${var//pat/rep}` can substitute directly.
func checkZC1094Pipe(node ast.Node) []Violation {
	infix, ok := node.(*ast.InfixExpression)
	if !ok || infix.Operator != "|" {
		return nil
	}
	right, ok := infix.Right.(*ast.SimpleCommand)
	if !ok || CommandIdentifier(right) != "sed" || len(right.Arguments) != 1 {
		return nil
	}
	if !zc1094IsSimpleSubstArg(right.Arguments[0]) {
		return nil
	}
	if !zc1094LeftIsEchoVar(infix.Left) {
		return nil
	}
	return []Violation{zc1094Violation(right.Token.Line, right.Token.Column)}
}

func zc1094Violation(line, col int) Violation {
	return Violation{
		KataID: "ZC1094",
		Message: "Use `${var//pattern/replacement}` instead of piping through `sed` for simple substitutions. " +
			"Parameter expansion avoids spawning an external process.",
		Line:   line,
		Column: col,
		Level:  SeverityStyle,
	}
}

// zc1094HereStringVar reports whether the sed command has a `s/…/…/`
// argument and is fed a single variable through a `<<<` here-string.
func zc1094HereStringVar(cmd *ast.SimpleCommand) bool {
	hasSubst := false
	hasHereString := false
	hasVar := false
	for _, arg := range cmd.Arguments {
		s := arg.String()
		if s != "" && s[0] == '-' {
			return false
		}
		if strings.Contains(s, "<<<") {
			hasHereString = true
			continue
		}
		if ident, ok := arg.(*ast.Identifier); ok && ident.Token.Type == token.VARIABLE {
			hasVar = true
			continue
		}
		if zc1094IsSimpleSubstArg(arg) {
			hasSubst = true
		}
	}
	return hasSubst && hasHereString && hasVar
}

// zc1094LeftIsEchoVar reports whether the left side of the pipe is
// `echo $var` or `print $var` — a single variable emitted to stdout.
func zc1094LeftIsEchoVar(left ast.Node) bool {
	cmd, ok := left.(*ast.SimpleCommand)
	if !ok || len(cmd.Arguments) != 1 {
		return false
	}
	name := CommandIdentifier(cmd)
	if name != "echo" && name != "print" {
		return false
	}
	ident, ok := cmd.Arguments[0].(*ast.Identifier)
	return ok && ident.Token.Type == token.VARIABLE
}

func zc1094IsSimpleSubstArg(arg ast.Node) bool {
	val := arg.String()
	if val != "" && val[0] == '-' {
		return false
	}
	return zc1094IsSimpleSubst(val)
}

// zc1094IsSimpleSubst reports whether v looks like a `s/pat/rep/`
// expression, optionally surrounded by single or double quotes.
func zc1094IsSimpleSubst(v string) bool {
	if zc1094IsRawSubst(v) {
		return true
	}
	if len(v) < 6 || (v[0] != '\'' && v[0] != '"') {
		return false
	}
	return zc1094IsRawSubst(v[1 : len(v)-1])
}

func zc1094IsRawSubst(v string) bool {
	if len(v) < 4 || v[0] != 's' {
		return false
	}
	switch v[1] {
	case '/', '|', '#':
		return true
	}
	return false
}

func init() {
	RegisterKata(ast.SimpleCommandNode, Kata{
		ID:    "ZC1095",
		Title: "Use `repeat N` for simple repetition",
		Description: "Zsh provides `repeat N do ... done` for running a block a fixed number of times. " +
			"It is cleaner than `for i in {1..N}` or C-style for loops when the iterator variable is unused.",
		Severity: SeverityStyle,
		Check:    checkZC1095,
		// Reuse the seq → {start..end} rewrite from ZC1061. The detector
		// here fires on a single-numeric-arg `seq N`, which fixZC1061
		// rewrites to `{1..N}` — exactly the brace expansion this kata
		// suggests for `for i in {1..N}`.
		Fix: fixZC1061,
	})
}

func checkZC1095(node ast.Node) []Violation {
	cmd, ok := node.(*ast.SimpleCommand)
	if !ok {
		return nil
	}

	ident, ok := cmd.Name.(*ast.Identifier)
	if !ok || ident.Value != "seq" {
		return nil
	}

	// Flag bare `seq N` calls (often used in `for i in $(seq N)`)
	// Only flag if seq has exactly one numeric argument
	if len(cmd.Arguments) != 1 {
		return nil
	}

	arg := cmd.Arguments[0].String()
	for _, ch := range arg {
		if ch < '0' || ch > '9' {
			return nil
		}
	}

	return []Violation{{
		KataID: "ZC1095",
		Message: "Use `repeat N do ... done` or `for i in {1..N}` instead of `seq N`. " +
			"Zsh has built-in constructs for repetition that avoid spawning an external process.",
		Line:   cmd.Token.Line,
		Column: cmd.Token.Column,
		Level:  SeverityStyle,
	}}
}

func init() {
	RegisterKata(ast.SimpleCommandNode, Kata{
		ID:    "ZC1096",
		Title: "Warn on `bc` for simple arithmetic",
		Description: "Zsh has built-in support for floating point arithmetic using `(( ... ))` or `$(( ... ))`. " +
			"Using `bc` is often unnecessary and slower.",
		Severity: SeverityStyle,
		Check:    checkZC1096,
	})
}

func checkZC1096(node ast.Node) []Violation {
	cmd, ok := node.(*ast.SimpleCommand)
	if !ok {
		return nil
	}

	if cmd.Name != nil && cmd.Name.String() == "bc" {
		return []Violation{{
			KataID:  "ZC1096",
			Message: "Zsh supports floating point arithmetic natively. You often don't need `bc`.",
			Line:    cmd.Token.Line,
			Column:  cmd.Token.Column,
			Level:   SeverityStyle,
		}}
	}

	return nil
}

func init() {
	RegisterKata(ast.FunctionDefinitionNode, Kata{
		ID:    "ZC1097",
		Title: "Declare loop variables as `local` in functions",
		Description: "Loop variables in `for` loops are global by default in Zsh functions. " +
			"Use `local` to scope them to the function before the loop.",
		Severity: SeverityStyle,
		Check:    checkZC1097,
	})
}

func checkZC1097(node ast.Node) []Violation {
	funcDef, ok := node.(*ast.FunctionDefinition)
	if !ok {
		return nil
	}

	violations := []Violation{}
	locals := make(map[string]bool)

	ast.Walk(funcDef.Body, func(n ast.Node) bool {
		if _, ok := n.(*ast.FunctionDefinition); ok && n != funcDef {
			return false
		}
		zc1043HarvestLocals(n, locals)
		zc1097HarvestDeclLocals(n, locals)
		if v, ok := zc1097UnscopedLoopVar(n, locals); ok {
			violations = append(violations, v)
		}
		return true
	})

	return violations
}

func zc1097HarvestDeclLocals(n ast.Node, locals map[string]bool) {
	decl, ok := n.(*ast.DeclarationStatement)
	if !ok {
		return
	}
	for _, assign := range decl.Assignments {
		if assign.Name != nil {
			locals[assign.Name.String()] = true
		}
	}
}

func zc1097UnscopedLoopVar(n ast.Node, locals map[string]bool) (Violation, bool) {
	loop, ok := n.(*ast.ForLoopStatement)
	if !ok || loop.Name == nil || locals[loop.Name.Value] {
		return Violation{}, false
	}
	// A positional parameter name (`for 1 in …`) is already scoped to the
	// function and cannot be declared with `local` — `local 1` is a zsh
	// error ("not an identifier: 1"). Skip all-numeric loop variables.
	if zc1097IsPositionalName(loop.Name.Value) {
		return Violation{}, false
	}
	return Violation{
		KataID: "ZC1097",
		Message: "Loop variable '" + loop.Name.Value + "' is used without 'local'. It will be global. " +
			"Use `local " + loop.Name.Value + "` before the loop.",
		Line:   loop.Name.Token.Line,
		Column: loop.Name.Token.Column,
		Level:  SeverityStyle,
	}, true
}

// zc1097IsPositionalName reports whether name is a positional parameter
// name (all decimal digits, such as `1` in `for 1 in …`). These are
// already function-local and cannot be declared with `local`.
func zc1097IsPositionalName(name string) bool {
	if name == "" {
		return false
	}
	for i := 0; i < len(name); i++ {
		if name[i] < '0' || name[i] > '9' {
			return false
		}
	}
	return true
}

func init() {
	RegisterKata(ast.SimpleCommandNode, Kata{
		ID:    "ZC1098",
		Title: "Use `(q)` flag for quoting variables in eval",
		Description: "When constructing a command string for `eval`, use the `(q)` flag (or `(qq)`, `(q-)`) to safely quote variables " +
			"and prevent command injection.",
		Severity: SeverityStyle,
		Check:    checkZC1098,
	})
}

func checkZC1098(node ast.Node) []Violation {
	cmd, ok := node.(*ast.SimpleCommand)
	if !ok {
		return nil
	}

	if cmd.Name != nil && cmd.Name.String() == "eval" {
		for _, arg := range cmd.Arguments {
			// A standalone parameter expansion that IS the whole eval
			// argument (`eval $cmd`, `eval "$REPLY"`, `eval ${(e)x}`) is the
			// var-as-command idiom: the variable holds the command string and
			// is meant to be word-split into a command. Quoting it with `(q)`
			// turns the entire value into one literal word, which breaks
			// execution (`command not found: echo hi`). The `(q)` advice only
			// applies when the variable is data embedded inside a larger
			// literal command (`eval "rm $path"`), so skip the standalone case.
			if zc1098IsStandaloneExpansion(arg) {
				continue
			}

			// Check if the argument string contains '$' and NOT '(q)'
			argStr := arg.String()
			// Very rough heuristic. Real parsing inside the string would be better but complex.
			// If arg contains '$' and not `(q)`, warn.
			// Also skip if it contains `(qq)` or `(q-)`.

			// We need to handle the case where user wrote `${(q)var}`.
			// arg.String() would be `${(q)var}`.

			// If we find `$` but no `(q`, warn.

			// Check for a parameter expansion. A `$` that introduces a
			// command (or arithmetic) substitution `$(` cannot be quoted
			// with the `(q)` flag — that flag applies only to parameter
			// expansions `${...}` / `$name` — so skip it. This keeps the
			// shell-init idiom `eval "$(tool init zsh)"` quiet while still
			// flagging `eval "$var"` and `eval "$(cmd) ${userdata}"`.
			hasVar := false
			for i := 0; i < len(argStr); i++ {
				if argStr[i] != '$' {
					continue
				}
				if i+1 < len(argStr) && argStr[i+1] == '(' {
					continue
				}
				hasVar = true
				break
			}

			if hasVar {
				// Check for quoting flags
				if !containsFlag(argStr) {
					return []Violation{{
						KataID:  "ZC1098",
						Message: "Use the `(q)` flag (or `(qq)`, `(q-)`) when using variables in `eval` to prevent injection.",
						Line:    cmd.Token.Line,
						Column:  cmd.Token.Column,
						Level:   SeverityStyle,
					}}
				}
			}
		}
	}

	return nil
}

// zc1098IsStandaloneExpansion reports whether the eval argument is a single
// parameter expansion with nothing else around it: a bare variable
// (`$cmd`), a `"$VAR"` whose only content is one expansion, or a flagged
// expansion such as `${(e)x}` parsed as an array access. These are the
// var-as-command forms where `(q)` quoting would break execution.
func zc1098IsStandaloneExpansion(arg ast.Node) bool {
	switch n := arg.(type) {
	case *ast.Identifier:
		// `eval $cmd` — the parser tags a bare expansion as a VARIABLE.
		return n.Token.Type == token.VARIABLE
	case *ast.ArrayAccess:
		// `eval ${(e)x}` and other single flagged/subscripted expansions.
		return true
	case *ast.StringLiteral:
		return zc1098StringIsSingleExpansion(n.Value)
	}
	return false
}

// zc1098StringIsSingleExpansion reports whether the quoted string literal
// holds exactly one parameter expansion and nothing else, e.g. `"$REPLY"`
// or `"${opts}"`. A leading literal (`"rm $path"`) or a second token makes
// it data-in-a-command, which still warrants the `(q)` advice.
func zc1098StringIsSingleExpansion(value string) bool {
	inner := value
	if len(inner) >= 2 && (inner[0] == '"' || inner[0] == '\'') && inner[len(inner)-1] == inner[0] {
		inner = inner[1 : len(inner)-1]
	}
	if len(inner) < 2 || inner[0] != '$' {
		return false
	}
	if inner[1] == '{' {
		return zc1098IsSingleBraceExpansion(inner)
	}
	// `$@` / `$*` expand all positional parameters as the command to run
	// (`eval "$@"` is the standard argument-dispatch idiom). Like a bare
	// `$cmd`, quoting them with `(q)` collapses the words and breaks
	// execution, so treat them as standalone too.
	if rest := inner[1:]; rest == "@" || rest == "*" {
		return true
	}
	return zc1098IsBareName(inner[1:])
}

// zc1098IsSingleBraceExpansion reports whether inner is exactly one
// `${...}` expansion with no trailing text after the matching close brace
// and no embedded whitespace.
func zc1098IsSingleBraceExpansion(inner string) bool {
	return strings.HasSuffix(inner, "}") &&
		strings.IndexByte(inner[2:len(inner)-1], '}') == -1 &&
		!strings.ContainsAny(inner, " \t")
}

// zc1098IsBareName reports whether s is a single run of identifier
// characters with no spaces or extra sigils (the `name` after `$`).
func zc1098IsBareName(s string) bool {
	if s == "" {
		return false
	}
	for i := 0; i < len(s); i++ {
		if !zc1098IsNameByte(s[i]) {
			return false
		}
	}
	return true
}

func zc1098IsNameByte(c byte) bool {
	return c == '_' || (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z') || (c >= '0' && c <= '9')
}

func containsFlag(s string) bool {
	// Simple check for (q), (qq), (q-)
	// This is not perfect (could be inside a string literal), but good enough for a linter warning.
	// We look for `(q` pattern after `$`.
	// e.g. `${(q)var}` or `$var[(q)...]`? No, flags are at start of expansion.
	// `${(q)...}` or `$(...)` (command subst is also dangerous in eval without q).

	// Let's just check if the string contains "(q".
	for i := 0; i < len(s)-1; i++ {
		if s[i] == '(' && s[i+1] == 'q' {
			return true
		}
	}
	return false
}

func init() {
	RegisterKata(ast.InfixExpressionNode, Kata{
		ID:    "ZC1099",
		Title: "Use `(f)` flag to split lines instead of `while read`",
		Description: "Zsh provides the `(f)` parameter expansion flag to split a string into lines. " +
			"Iterating over `${(f)variable}` is often cleaner and faster than piping to `while read`.",
		Severity: SeverityStyle,
		Check:    checkZC1099,
	})
}

func checkZC1099(node ast.Node) []Violation {
	infix, ok := node.(*ast.InfixExpression)
	if !ok {
		return nil
	}

	if infix.Operator == "|" {
		if whileLoop, ok := infix.Right.(*ast.WhileLoopStatement); ok {
			foundRead := false
			for _, stmt := range whileLoop.Condition.(*ast.BlockStatement).Statements {
				if exprStmt, ok := stmt.(*ast.ExpressionStatement); ok {
					if simpleCmd, ok := exprStmt.Expression.(*ast.SimpleCommand); ok && simpleCmd.Name != nil && simpleCmd.Name.String() == "read" {
						foundRead = true
						break
					}
				}
			}

			if foundRead {
				return []Violation{{
					KataID:  "ZC1099",
					Message: "Consider using `for line in ${(f)variable}` instead of `... | while read line`. It's faster and cleaner in Zsh.",
					Line:    infix.Token.Line,
					Column:  infix.Token.Column,
					Level:   SeverityStyle,
				}}
			}
		}
	}
	return nil
}
