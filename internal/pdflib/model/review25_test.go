package model

import (
	"reflect"
	"testing"
)

func TestMatrixMultiply(t *testing.T) {
	translate, shear := Matrix{1, 0, 0, 1, 10, 20}, Matrix{1, 1, 0, 1, 0, 0}
	// punkt (0, 0): przesunięcie do (10, 20), potem pochylenie do (10, 30)
	if got := translate.Multiply(shear); got != (Matrix{1, 1, 0, 1, 10, 30}) {
		t.Error(got)
	}
	if got := shear.Multiply(translate); got != (Matrix{1, 1, 0, 1, 10, 20}) {
		t.Error(got)
	}
	// część liniowa nieprzemienna: obrót o 90°, potem odbicie
	if got := (Matrix{0, 1, -1, 0, 0, 0}).Multiply(Matrix{1, 0, 0, -1, 0, 0}); got != (Matrix{0, -1, -1, 0, 0, 0}) {
		t.Error(got)
	}
}

func TestCryptFilterArray(t *testing.T) {
	stream := ObjStream{Args: ObjDict{"Filter": ObjArray{ObjName("Crypt")}}}
	if !stream.bypassEncrypt() {
		t.Error("[/Crypt] powinno wyłączać szyfrowanie strumienia")
	}
}

func TestCloneUserProperties(t *testing.T) {
	props := AttributeUserProperties{{N: "a", V: ObjInt(1)}, {N: "b", V: ObjInt(2)}}
	if got := props.Clone(); !reflect.DeepEqual(got, props) {
		t.Errorf("%v zamiast %v", got, props)
	}
}
