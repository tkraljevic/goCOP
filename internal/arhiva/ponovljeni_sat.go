package arhiva

import "time"

// Sat koji se pri prelasku na zimsko vrijeme ponavlja. Datoteka niza u našem
// vremenu nosi sat bez pomaka, pa su 2 sata po ljetnom i 2 sata po zimskom
// vremenu u njoj isti zapis „02:00:00”. Gradnja takve retke čita kao jedan
// trenutak i vrijedi zadnji. Dopuna ne smije ni zapisati isti sat dvaput kad
// je u nizu bio jednom, ni izgubiti drugi kad su u njemu oba:
//
//   - kad datoteka ima oba retka, prvi je ljetni, a drugi zimski, jer ih upis
//     zapisuje redom kojim su izmjereni (razdvojiPonovljeniSat);
//   - kad ima samo jedan, ne vidi se koji je. Nova vrijednost za taj sat tada
//     ga zamijeni, kao i svaki drugi isti sat (makniPonovljeniSat).

// drugiPut je trenutak u kojem sat u zoni pokazuje isto što i u trenutku t;
// ima je laž kad se taj sat ne ponavlja.
func drugiPut(t time.Time, zona *time.Location) (drugi time.Time, ima bool) {
	_, pomak := t.In(zona).Zone()
	for _, razmak := range []int{-3600, 3600} {
		drugi = t.Add(time.Duration(razmak) * time.Second)
		if _, p := drugi.In(zona).Zone(); p+razmak == pomak {
			return drugi, true
		}
	}
	return time.Time{}, false
}

// razdvojiPonovljeniSat retcima jedne datoteke koji nose isti ponovljeni sat
// vraća dva različita trenutka. Niz po danu ostaje kakav jest: ondje trenutak
// prvog od dva sata već drži dan.
func razdvojiPonovljeniSat(redci []Redak, zona *time.Location) []Redak {
	prvi := map[int64]int{}
	for i := range redci {
		t := redci[i].Vrijeme
		drugi, ponavljaSe := drugiPut(t, zona)
		if !ponavljaSe || redci[i].izDatotekeDana {
			continue
		}
		j, ima := prvi[t.Unix()]
		switch {
		case !ima:
			prvi[t.Unix()] = i
		case drugi.Before(t):
			redci[j].Vrijeme = drugi
		default:
			redci[i].Vrijeme = drugi
		}
	}
	return redci
}

// makniPonovljeniSat miče iz zatečenih redaka (po trenutku) onaj koji bi uz
// novi redak r bio zapisan drugi put pod istim satom. Kad niz ima i sam sat
// retka r, ima oba, pa drugi ostaje.
func makniPonovljeniSat(zateceni map[kljucRetka]Redak, r Redak, zona *time.Location) {
	drugi, ponavljaSe := drugiPut(r.Vrijeme, zona)
	if _, ima := zateceni[kljucZaRedak(r)]; ima || !ponavljaSe || r.PoDanu {
		return
	}
	k := kljucRetka{kad: drugi.Unix(), poDanu: false}
	if _, ima := zateceni[k]; ima {
		delete(zateceni, k)
	}
}
