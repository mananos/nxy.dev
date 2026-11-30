package configedit

import "testing"

func TestBatchesPauseIsABool(t *testing.T) {
	if !IsField("batches.pause") {
		t.Fatal("batches.pause is not a field")
	}
	for _, v := range []any{true, false, nil} {
		if ok, why := Validate("batches.pause", v); !ok {
			t.Errorf("%v rejected: %s", v, why)
		}
	}
	for _, v := range []any{"yes", "true", 1} {
		if ok, _ := Validate("batches.pause", v); ok {
			t.Errorf("%v accepted", v)
		}
	}
}
