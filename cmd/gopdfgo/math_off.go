//go:build nomath

package main

import "github.com/polestorm/gopdfgo/htmlpdf"

// mathFunc: bez adaptera gomathgo (znacznik nomath) wzory MathML zostają tekstem (ADR 0057).
var mathFunc htmlpdf.MathFunc
