package tree

import "testing"

func TestUnpackOrder(t *testing.T) {
	inner := ResumeStack{7: nil}
	for range 50 { // kolejność iteracji po mapie jest losowa
		if k, v := (ResumeStack{5: nil, 2: inner, overflowKey: nil, 9: nil}).Unpack(); k != 2 || !v.Equals(inner) {
			t.Fatal(k, v)
		}
	}
	if k, _ := (ResumeStack{-65: nil}).Unpack(); k != -65 {
		t.Fatal(k)
	}
}
