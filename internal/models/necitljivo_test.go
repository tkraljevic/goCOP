package models

import "testing"

func TestNecitljivoKazeStoNedostaje(t *testing.T) {
	n := Necitljivo{"povijest kote nule", "ograde niza"}
	if s := n.Objasnjenje("ove letve"); s != "Dio ove letve ne da se pročitati, pa ga ovdje ne vidiš: povijest kote nule, ograde niza. Zato izmjene sada ne možeš spremiti: izbrisale bi ono što je prije upisano. Ne briši zapis, nego javi kukcem." {
		t.Error(s)
	}
	if s := n.Greska("letve").Error(); s != "dio letve ne da se pročitati (povijest kote nule, ograde niza), a upis bi ga izbrisao. Ništa nije promijenjeno. Javi to kukcem" {
		t.Error(s)
	}
}
