package parser

import (
	"slices"
	"strings"
)

// Podstawianie var() (gopdfgo; CSS Custom Properties 1 § 2.3 i § 3). Zastępuje resolveVar ze źródła, które
// drugie użycie tej samej zmiennej w jednej funkcji brało za cykl, gubiło funkcje zagnieżdżone bez var(),
// nie zaglądało do nawiasów i usuwało przecinki z wartości zastępczej.

// maxVarTokens ogranicza liczbę tokenów wstawionych za var() w jednej deklaracji: zmienne podwajające się
// nawzajem dają wykładniczo dużo tokenów, a CSS Variables 1 § 3.3 pozwala uznać taką wartość za nieważną.
const maxVarTokens = 1 << 16

// blockContent zwraca zawartość funkcji albo bloku w nawiasach.
func blockContent(token Token) ([]Token, bool) {
	switch token := token.(type) {
	case FunctionBlock:
		return token.Arguments, true
	case ParenthesesBlock:
		return token.Arguments, true
	case SquareBracketsBlock:
		return token.Arguments, true
	case CurlyBracketsBlock:
		return token.Arguments, true
	}
	return nil, false
}

func isVarFunction(token Token) (FunctionBlock, bool) {
	fn, ok := token.(FunctionBlock)
	return fn, ok && strings.EqualFold(fn.Name, "var")
}

// varArguments rozkłada argumenty var(): nazwę zmiennej i wartość zastępczą (z przecinkami i odstępami).
func varArguments(fn FunctionBlock) (name string, fallback []Token, hasFallback, ok bool) {
	for i, token := range fn.Arguments {
		switch token := token.(type) {
		case Whitespace, Comment:
			continue
		case Ident:
			if name != "" || !strings.HasPrefix(token.Value, "--") {
				return "", nil, false, false
			}
			name = token.Value
		default:
			if name == "" || !IsLiteral(token, ",") {
				return "", nil, false, false
			}
			return name, fn.Arguments[i+1:], true, true
		}
	}
	return name, nil, false, name != ""
}

// HasVar mówi, czy token zawiera poprawną funkcję var(), także w głębi funkcji i nawiasów.
func HasVar(token Token) bool {
	if fn, isVar := isVarFunction(token); isVar {
		_, _, _, ok := varArguments(fn)
		return ok
	}
	content, _ := blockContent(token)
	return slices.ContainsFunc(content, HasVar)
}

type varSubstitution struct {
	lookup func(name string) ([]Token, bool)
	active []string        // zmienne w trakcie podstawiania
	cyclic map[string]bool // zmienne należące do cyklu
	budget int
}

// SubstituteVars zastępuje funkcje var() wartością zmiennej albo wartością zastępczą. Funkcja lookup podaje
// wartość zmiennej, która sama może zawierać var(). Zwraca false, gdy deklaracja jest nieważna w chwili
// obliczania: zmiennej nie ma i brak wartości zastępczej, zmienna należy do cyklu albo wynik jest za duży.
func SubstituteVars(tokens []Token, lookup func(name string) ([]Token, bool)) ([]Token, bool) {
	s := varSubstitution{lookup: lookup, budget: maxVarTokens}
	return s.substitute(tokens)
}

// SubstituteVariable zwraca wartość zmiennej name z podstawionymi var().
func SubstituteVariable(name string, lookup func(name string) ([]Token, bool)) ([]Token, bool) {
	s := varSubstitution{lookup: lookup, budget: maxVarTokens}
	return s.variable(name)
}

func (s *varSubstitution) variable(name string) ([]Token, bool) {
	if i := slices.Index(s.active, name); i >= 0 {
		if s.cyclic == nil {
			s.cyclic = map[string]bool{}
		}
		for _, member := range s.active[i:] {
			s.cyclic[member] = true
		}
		return nil, false
	}
	value, ok := s.lookup(name)
	if !ok {
		return nil, false
	}
	s.active = append(s.active, name)
	out, ok := s.substitute(value)
	s.active = s.active[:len(s.active)-1]
	return out, ok && !s.cyclic[name]
}

func (s *varSubstitution) substitute(tokens []Token) ([]Token, bool) {
	if !slices.ContainsFunc(tokens, HasVar) {
		s.charge(tokens)
		return tokens, s.budget > 0
	}
	out := make([]Token, 0, len(tokens))
	for _, token := range tokens {
		s.budget--
		if s.budget <= 0 {
			return nil, false
		}
		if fn, isVar := isVarFunction(token); isVar {
			name, fallback, hasFallback, ok := varArguments(fn)
			if !ok {
				return nil, false
			}
			value, ok := s.variable(name)
			if !ok && hasFallback && s.budget > 0 {
				value, ok = s.substitute(fallback)
			}
			if !ok {
				return nil, false
			}
			out = append(out, value...)
			continue
		}
		if !HasVar(token) {
			out = append(out, token)
			continue
		}
		content, _ := blockContent(token)
		inner, ok := s.substitute(content)
		if !ok {
			return nil, false
		}
		switch token := token.(type) {
		case FunctionBlock:
			out = append(out, NewFunctionBlock(token.pos, token.Name, inner))
		case ParenthesesBlock:
			out = append(out, ParenthesesBlock{inner, token.pos})
		case SquareBracketsBlock:
			out = append(out, SquareBracketsBlock{inner, token.pos})
		case CurlyBracketsBlock:
			out = append(out, CurlyBracketsBlock{inner, token.pos})
		}
	}
	return out, true
}

// charge odejmuje od limitu liczbę tokenów razem z zawartością bloków.
func (s *varSubstitution) charge(tokens []Token) {
	s.budget--
	for _, token := range tokens {
		if s.budget <= 0 {
			return
		}
		s.budget--
		if content, ok := blockContent(token); ok {
			s.charge(content)
		}
	}
}
