// SPDX-License-Identifier: MIT
// Copyright the ZShellCheck contributors.
package parser

import (
	"testing"

	"github.com/afadesigns/zshellcheck/pkg/ast"
	"github.com/afadesigns/zshellcheck/pkg/lexer"
	"github.com/afadesigns/zshellcheck/pkg/token"
)

func TestArrayAccessGuard(t *testing.T) {
	tests := []struct {
		src  string
		want bool
	}{
		{"${dir:?}", true},
		{"${dir:?missing path}", true},
		{"${dir:?${message}}", true},
		{"${files[1]:?}", true},
		{"${files[1,(i)(-|--)]:?}", true},
		{"${files[@]:?missing}", true},
		{"${1:?}", true},
		{"${(q)dir:?}", true},
		{"${${dir}:?}", true},
		{"${dir}", false},
		{"${dir?}", false},
		{"${dir?missing}", false},
		{"${dir: ?}", false},
		{"${dir::?}", false},
		{"${dir:-fallback:?}", false},
		{"${dir:-fallback[1]:?}", false},
		{"${dir-fallback:?}", false},
		{"${dir//old/:?}", false},
		{"${dir:-${other:?}}", false},
		{"${files[1]:-${other:?}}", false},
		{"${${dir:?}}", false},
	}
	for _, tt := range tests {
		p := New(lexer.New(tt.src))
		exp, ok := p.parseArrayAccess().(*ast.ArrayAccess)
		if !ok || len(p.Errors()) != 0 {
			t.Errorf("%s: expected parameter expansion, got %v, errors %v", tt.src, exp, p.Errors())
			continue
		}
		if exp.Guarded != tt.want {
			t.Errorf("%s: Guarded = %v, want %v", tt.src, exp.Guarded, tt.want)
		}
	}
}

func TestFlaggedSubscriptRange(t *testing.T) {
	for _, src := range []string{
		"args=(${@[1,(i)(-|--)]})",
		"args=(${argv[2,(I)(foo|bar)]})",
		"print ${arr[1,(r)(foo|[ab]ar)]} | cat",
		"print ${arr[1,(R)(${key[1]}|other)]}",
	} {
		p := New(lexer.New(src + "; print after"))
		program := p.ParseProgram()
		if errs := p.Errors(); len(errs) != 0 {
			t.Errorf("%s: unexpected parser errors: %v", src, errs)
		}
		if len(program.Statements) != 2 || program.Statements[1].String() != "print after" {
			t.Errorf("%s: expected a separate trailing command, got %q", src, program.String())
		}
	}
}

func TestFlaggedSubscriptRangeErrors(t *testing.T) {
	for _, src := range []string{
		"${arr[1,(-|--)]}",
		"${arr[1,(index + |)]}",
		"${arr[1,(unknown)(-|--)]}",
		"${arr[1,(i)(-|--]}",
		"${arr[1,(r)(foo|[)])]}",
		"${arr[1, (i)(-|--)]}",
		"${arr[1,(i)(-|--)",
		"(( 1, (i)(-|--) ))",
	} {
		p := New(lexer.New(src))
		p.ParseProgram()
		if len(p.Errors()) == 0 {
			t.Errorf("%s: expected a parser error", src)
		}
	}
}

func TestSubscriptRangeBounds(t *testing.T) {
	for src, want := range map[string]string{
		"${@[1,(i)(-|--)]}":       "(1 , (i)(-|--))",
		"${arr[1,(r)(foo|[()])]}": "(1 , (r)(foo|[()]))",
		"${arr[1,3]}":             "(1 , 3)",
		"${arr[a|b,4]}":           "((a | b) , 4)",
		"${arr[i+(1,2),j+3]}":     "((i + ((1 , 2))) , (j + 3))",
		"${arr[1,(last+1)]}":      "(1 , ((last + 1)))",
	} {
		p := New(lexer.New(src + " | cat"))
		exp, ok := p.parseArrayAccess().(*ast.ArrayAccess)
		if !ok || exp.Index == nil || len(p.Errors()) != 0 {
			t.Errorf("%s: expected a range, got %v, errors %v", src, exp, p.Errors())
			continue
		}
		if exp.Index.String() != want || !p.peekTokenIs(token.PIPE) {
			t.Errorf("%s: got index %q followed by %q, want %q followed by |",
				src, exp.Index.String(), p.peekToken.Literal, want)
		}
	}
}

func TestFlaggedSubscriptRangeMissingBracket(t *testing.T) {
	p := New(lexer.New("${arr[1,(i)(-|--)}; print after"))
	program := p.ParseProgram()
	if len(p.Errors()) == 0 || len(program.Statements) != 2 || program.Statements[1].String() != "print after" {
		t.Fatalf("expected a bracket error followed by a separate command, got %v and %q", p.Errors(), program.String())
	}
}

func TestSubscriptUnclosedParameter(t *testing.T) {
	p := New(lexer.New("args=(${@[1,(i)(-|${val)]}); print after"))
	program := p.ParseProgram()
	if len(p.Errors()) == 0 || len(program.Statements) != 2 || program.Statements[1].String() != "print after" {
		t.Fatalf("expected a missing brace and a separate command, got %v and %q", p.Errors(), program.String())
	}
}

func TestParameterWordSplitting(t *testing.T) {
	for src, split := range map[string]bool{
		"${dir:?}": false, "${=dir:?}": true, "${==dir:?}": false,
		"${~dir:?}": false, "${^=dir:?}": true, "${=files[1]:?}": true,
	} {
		p := New(lexer.New(src))
		exp, ok := p.parseArrayAccess().(*ast.ArrayAccess)
		if !ok || len(p.Errors()) > 0 || !exp.Guarded || exp.Split != split {
			t.Errorf("%s: expected guarded expansion with splitting %t, got %#v (%v)", src, split, exp, p.Errors())
		}
	}
}
