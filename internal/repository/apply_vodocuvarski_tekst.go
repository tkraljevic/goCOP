package repository

import (
	"slices"
	"time"
)

// oznaciZastarjeliTekst označava verzije čiji je vodočuvarov tekst druga
// verzija u povijesti zamijenila (supersedes s drukčijim NapisanoAt), pa
// noviji tekst vrijedi i kad sat računala koje ga je upisalo kasni.
func oznaciZastarjeliTekst(verzije []verzijaLista) []verzijaLista {
	rubovi := ruboviTeksta(verzije)
	if len(rubovi) == 0 {
		return verzije
	}
	zastarjeli := zastarjeliCvorovi(rubovi)
	if len(zastarjeli) == 0 {
		return verzije
	}
	out := slices.Clone(verzije)
	for i := range out {
		if out[i].list.NapisanoAt != nil && zastarjeli[kljucVremena(*out[i].list.NapisanoAt)] {
			out[i].tekstZastario = true
		}
	}
	return out
}

// zastarjeliRazlikuje javlja imaju li obje verzije vodočuvarov upis i je li
// samo jednoj tekst zamijenjen novijim po lancu supersedes.
func zastarjeliRazlikuje(v, w verzijaLista) bool {
	return v.list.NapisanoAt != nil && w.list.NapisanoAt != nil && v.tekstZastario != w.tekstZastario
}

// ruboviTeksta gradi usmjereni graf zamjena vodočuvarova teksta: rub od→do
// znači da je živi nacrt s vremenom do zamijenio (supersedes) živi nacrt s
// drukčijim vremenom od. Ispravak koji je oznakom ostao ispod verzije koju
// zamjenjuje ne broji se: nestao je, pa ga popis nestalih ispravaka nudi
// administratoru (nestali_ispravci.go).
func ruboviTeksta(verzije []verzijaLista) map[string][]string {
	poOznaci := mapaZivihNacrta(verzije)
	rubovi := map[string][]string{}
	for _, w := range verzije {
		prije, ima := poOznaci[w.zamijenila]
		if !ima || w.verzija < w.zamijenila || !jeZiviNacrtSTekstom(w) {
			continue
		}
		dodajRub(rubovi, kljucVremena(*prije.list.NapisanoAt), kljucVremena(*w.list.NapisanoAt))
	}
	return rubovi
}

// mapaZivihNacrta indeksira žive nacrte s vodočuvarovim upisom po oznaci verzije.
func mapaZivihNacrta(verzije []verzijaLista) map[string]verzijaLista {
	out := map[string]verzijaLista{}
	for _, v := range verzije {
		if jeZiviNacrtSTekstom(v) && v.verzija != "" {
			out[v.verzija] = v
		}
	}
	return out
}

// dodajRub dodaje usmjereni rub od→do ako su čvorovi različiti i rub još ne postoji.
func dodajRub(rubovi map[string][]string, od, do string) {
	if od != do && !slices.Contains(rubovi[od], do) {
		rubovi[od] = append(rubovi[od], do)
	}
}

// jeZiviNacrtSTekstom javlja je li verzija živi nacrt s vodočuvarovim upisom.
func jeZiviNacrtSTekstom(v verzijaLista) bool {
	return !v.arhivirana && prednostVerzije(v.list) == prednostNacrta && v.list.NapisanoAt != nil
}

// kljucVremena daje kanonski ključ trenutka u UTC-u za čvorove grafa zamjena.
func kljucVremena(t time.Time) string { return t.UTC().Format(time.RFC3339Nano) }

// zastarjeliCvorovi vraća čvorove iz kojih postoji put do čvora bez povratka:
// takav je tekst strogo zamijenjen, dok u ciklusima bez izlaza nijedan ne
// zastarijeva.
func zastarjeliCvorovi(rubovi map[string][]string) map[string]bool {
	doseg := map[string]map[string]bool{}
	for a := range rubovi {
		doseg[a] = dosegIz(rubovi, a)
	}
	out := map[string]bool{}
	for a, do := range doseg {
		for b := range do {
			if !doseg[b][a] {
				out[a] = true
				break
			}
		}
	}
	return out
}

// dosegIz vraća sve čvorove dostižne iz početnog čvora a po rubovima grafa.
func dosegIz(rubovi map[string][]string, a string) map[string]bool {
	posjeceno := map[string]bool{}
	red := append([]string(nil), rubovi[a]...)
	for len(red) > 0 {
		x := red[0]
		red = red[1:]
		if posjeceno[x] {
			continue
		}
		posjeceno[x] = true
		red = append(red, rubovi[x]...)
	}
	return posjeceno
}
