package arhiva

import "time"

// RazlikaUpisa kaže što bi upis datoteke promijenio u nizu koji stablo već
// ima, i kad se niz dopunjuje i kad se zamjenjuje. Broji se onako kako niz
// čita gradnja: sat koji se pri prelasku na zimsko vrijeme ponavlja jedan je
// sat, jer ga datoteka u našem vremenu ne razlikuje.
type RazlikaUpisa struct {
	Zateceno      int // vrijednosti koje niz već ima
	Novih         int // dopuna: trenuci kojih u nizu još nema
	Promijenjenih int // dopuna: isti trenutak, druga vrijednost
	Nestaje       int // zamjena: vrijednosti kojih u datoteci nema
	// OdNestaje i DoNestaje su prva i zadnja vrijednost koju bi zamjena
	// odnijela; bez njih su prazni.
	OdNestaje, DoNestaje time.Time
}

// Ostaje je koliko zatečenih vrijednosti dopuna ostavi kakve jesu.
func (r RazlikaUpisa) Ostaje() int { return r.Zateceno - r.Promijenjenih }

// UsporediUpis uspoređuje nove retke sa zatečenim nizom i ništa ne upisuje.
// Niz koji se ne da pročitati do kraja vraća grešku: takav dopuna odbije.
func UsporediUpis(koren, sliv, letva, izvor, velicina, vrsta string, novi []Redak) (RazlikaUpisa, error) {
	stari, err := PostojeciRedci(koren, sliv, letva, izvor, velicina, vrsta)
	if err != nil {
		return RazlikaUpisa{}, err
	}
	stari, novi = uskladiDane(stari, novi, izvor, vrsta)
	zona := zonaIzvora(izvor)
	prije, izDatoteke := procitanNatrag(stari, zona), procitanNatrag(novi, zona)
	r := RazlikaUpisa{Zateceno: len(prije)}
	for kad, v := range procitanNatrag(spojiRetke(stari, novi, zona), zona) {
		if s, ima := prije[kad]; !ima {
			r.Novih++
		} else if s != v {
			r.Promijenjenih++
		}
	}
	for k := range prije {
		if _, ima := izDatoteke[k]; !ima {
			r.nestaje(time.Unix(k.kad, 0))
		}
	}
	return r, nil
}

// nestaje broji vrijednost koju bi zamjena odnijela i širi razdoblje na nju.
func (r *RazlikaUpisa) nestaje(kad time.Time) {
	r.Nestaje++
	if r.OdNestaje.IsZero() || kad.Before(r.OdNestaje) {
		r.OdNestaje = kad
	}
	if kad.After(r.DoNestaje) {
		r.DoNestaje = kad
	}
}

// procitanNatrag vraća vrijednosti po ključu retka kakve bi se pročitale iz
// zapisane datoteke. Kad dva retka iste vrste padnu na isti zapisani sat,
// vrijedi kasniji, kao i u datoteci.
func procitanNatrag(redci []Redak, zona *time.Location) map[kljucRetka]string {
	out := make(map[kljucRetka]string, len(redci))
	zadnji := make(map[kljucRetka]time.Time, len(redci))
	for _, r := range redci {
		t, imaSat, _ := vrijemeNiza(vrijemeUCSV(r, zona), zona) // vrijeme koje je napisao upis uvijek se pročita
		k := kljucRetka{kad: t.Unix(), poDanu: !imaSat}
		if r.Vrijeme.Before(zadnji[k]) {
			continue
		}
		out[k], zadnji[k] = brojUCSV(r.Vrijednost), r.Vrijeme
	}
	return out
}
