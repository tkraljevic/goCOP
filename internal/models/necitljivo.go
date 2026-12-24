package models

import (
	"fmt"
	"strings"
)

// Necitljivo su nazivi dijelova zapisa koji se u bazi ne daju pročitati.
// Zapis se svejedno prikazuje, s ostalim podacima, ali se ne sprema: prazno bi
// se upisalo preko sadržaja koji možda još postoji.
type Necitljivo []string

// Objasnjenje je rečenica za stranicu zapisa; cega je zapis u genitivu, npr.
// „ove letve”
func (n Necitljivo) Objasnjenje(cega string) string {
	return fmt.Sprintf("Dio %s ne da se pročitati, pa ga ovdje ne vidiš: %s. Zato izmjene sada ne možeš spremiti: izbrisale bi ono što je prije upisano. Ne briši zapis, nego javi kukcem.",
		cega, strings.Join(n, ", "))
}

// Greska je razlog zašto upis nije prošao; cega je zapis u genitivu, npr.
// „letve”. Ne kaže koja radnja nije prošla, jer isti upis služi i spremanju i
// ovjeri i bilješci.
func (n Necitljivo) Greska(cega string) error {
	return fmt.Errorf("dio %s ne da se pročitati (%s), a upis bi ga izbrisao. Ništa nije promijenjeno. Javi to kukcem",
		cega, strings.Join(n, ", "))
}
