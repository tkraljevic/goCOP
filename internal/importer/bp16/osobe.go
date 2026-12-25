package bp16

import (
	"slices"
	"strings"

	"golang.org/x/text/unicode/norm"
)

// Osobe iz BP16 i njihovi računi u goCOP-u. Veza ide po punom imenu, pa zapis
// osobe koju ime ne određuje jednoznačno ne ide nikome, nego se ispiše.

// KorisnikUvoza je račun u goCOP-u kojem se zapisi pripisuju
type KorisnikUvoza struct {
	ID      string
	Ime     string
	Sektor  string
	AreaID  int  // branjeno područje iz zaduženja; 0 kad ga nema
	Dvojnik bool // isto ime nosi još koji račun
}

// osobeBP16 su osobe iz BP16 po oznaci i računi u goCOP-u po imenu
type osobeBP16 struct {
	imena     map[string]string
	izvorno   map[string]string // ime kako piše u BP16, po oznaci
	ponovljen map[string]bool   // ime koje u BP16 nosi više osoba
	racuni    map[string]KorisnikUvoza
	poRacunu  map[string]KorisnikUvoza // računi po oznaci
	spojeni   map[string]bool          // imena koja se s računom ne podudaraju do slova
}

// urediIme svodi ime na oblik za usporedbu: jedan razmak između riječi, a
// slovo s kvačicom ili crticom zapisano kao jedan znak. Slovo ostaje svoje,
// č nije c, jer to mogu biti dvije osobe.
func urediIme(ime string) string {
	return norm.NFC.String(strings.Join(strings.Fields(ime), " "))
}

// racuniPoImenu su računi po uređenom imenu. Ime koje tek tako nosi više
// računa označi se kao dvojnik.
func racuniPoImenu(racuni map[string]KorisnikUvoza) map[string]KorisnikUvoza {
	out := make(map[string]KorisnikUvoza, len(racuni))
	for ime, k := range racuni {
		ime = urediIme(ime)
		_, ima := out[ime]
		k.Dvojnik = k.Dvojnik || ima
		out[ime] = k
	}
	return out
}

// osobeIz čita osobe iz provjerenih zbirki
func osobeIz(zbirke procitano, racuni map[string]KorisnikUvoza) osobeBP16 {
	o := osobeBP16{imena: map[string]string{}, izvorno: map[string]string{}, ponovljen: map[string]bool{},
		racuni: racuniPoImenu(racuni), poRacunu: map[string]KorisnikUvoza{}, spojeni: map[string]bool{}}
	for _, k := range racuni {
		o.poRacunu[k.ID] = k
	}
	vidjeno := map[string]bool{}
	for _, k := range redovi[userRow](zbirke, zbirkaKorisnika) {
		izvorno := strings.TrimSpace(k.FirstName + " " + k.LastName)
		ime := urediIme(izvorno)
		o.ponovljen[ime] = vidjeno[ime]
		o.imena[k.ID], o.izvorno[k.ID], vidjeno[ime] = ime, izvorno, true
	}
	return o
}

// racun nalazi račun osobe iz BP16. Razlog nije prazan kad se račun ne može
// odrediti; zapis te osobe se ne uvozi.
func (o osobeBP16) racun(oznaka string) (k KorisnikUvoza, razlog string) {
	ime, poznata := o.imena[oznaka]
	k, ima := o.racuni[ime]
	switch {
	case oznaka == "":
		return k, "zapis bez osobe"
	case !poznata:
		return k, "osoba " + oznaka + ", nema je u zbirci " + zbirkaKorisnika
	case o.ponovljen[ime]:
		return k, ime + ", to ime u BP16 nosi više osoba"
	case !ima:
		return k, ime + ", nema računa u goCOP-u"
	case k.Dvojnik:
		return k, ime + ", to ime u goCOP-u nosi više računa"
	}
	if izvorno := o.izvorno[oznaka]; izvorno != k.Ime {
		o.spojeni["„"+izvorno+"” iz BP16 ide na račun „"+k.Ime+"”"] = true
	}
	return k, ""
}

// spojenaImena su osobe kojima se ime u BP16 i na računu razlikuje samo
// razmakom ili zapisom slova, za izvješće
func (o osobeBP16) spojenaImena() []string {
	out := make([]string, 0, len(o.spojeni))
	for s := range o.spojeni {
		out = append(out, s)
	}
	slices.Sort(out)
	return out
}

// bezPodrucja je razlog kad osobi nema na koje bi područje zapis išao. Bez
// područja zapis bi otišao u zajednički kanal, na sva računala u mreži.
func bezPodrucja(ime string) string {
	return ime + ", nema zaduženje u branjenom području"
}
