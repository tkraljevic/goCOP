package arhiva

import "testing"

// ZadaniIzvori je kopija: izmjena kopije ne mijenja zadanu tablicu.
func TestZadaniIzvoriSuKopija(t *testing.T) {
	kopija := ZadaniIzvori()
	if len(kopija) != len(zadaniIzvori) || kopija[0] != zadaniIzvori[0] {
		t.Fatalf("kopija %d, zadano %d", len(kopija), len(zadaniIzvori))
	}
	kopija[0].Tocnost = -1
	if zadaniIzvori[0].Tocnost == -1 {
		t.Error("izmjena kopije promijenila je zadanu tablicu")
	}
}
