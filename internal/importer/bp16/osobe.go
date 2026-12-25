package bp16

import "strings"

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
	ponovljen map[string]bool // ime koje u BP16 nosi više osoba
	racuni    map[string]KorisnikUvoza
}

// osobeIz čita osobe iz provjerenih zbirki
func osobeIz(zbirke procitano, racuni map[string]KorisnikUvoza) osobeBP16 {
	o := osobeBP16{imena: map[string]string{}, ponovljen: map[string]bool{}, racuni: racuni}
	vidjeno := map[string]bool{}
	for _, k := range redovi[userRow](zbirke, zbirkaKorisnika) {
		ime := strings.TrimSpace(k.FirstName + " " + k.LastName)
		o.ponovljen[ime] = vidjeno[ime]
		o.imena[k.ID], vidjeno[ime] = ime, true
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
	return k, ""
}

// bezPodrucja je razlog kad osobi nema na koje bi područje zapis išao. Bez
// područja zapis bi otišao u zajednički kanal, na sva računala u mreži.
func bezPodrucja(ime string) string {
	return ime + ", nema zaduženje u branjenom području"
}
