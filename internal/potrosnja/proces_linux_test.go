package potrosnja

import "testing"

func TestRezidentneStraniceIzStatm(t *testing.T) {
	if n, ok := rezidentneStranice("25000 10450 900 120 0 8000 0\n"); !ok || n != 10450 {
		t.Fatalf("%d %v", n, ok)
	}
	for _, los := range []string{"", "25000", "25000 x"} {
		if _, ok := rezidentneStranice(los); ok {
			t.Fatalf("%q je pročitan", los)
		}
	}
}
