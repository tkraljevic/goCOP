package peers

import "time"

// VrstaUpozorenja kaže o čemu je upozorenje na ploči razmjene; rečenicu
// piše aplikacija
type VrstaUpozorenja string

// Vrste upozorenja na ploči razmjene, s poljima Upozorenja koja nose
const (
	UpozorenjeBezMreze          VrstaUpozorenja = "bez_mreze"           // ovo računalo nije ni u jednoj mreži
	UpozorenjeBezRacunala       VrstaUpozorenja = "bez_racunala"        // nema nijednog poznatog računala
	UpozorenjeRucnaRazmjena     VrstaUpozorenja = "rucna_razmjena"      // automatska razmjena je isključena
	UpozorenjeNijednaRazmjena   VrstaUpozorenja = "nijedna_razmjena"    // još nijedna razmjena nije uspjela
	UpozorenjeDugoBezRazmjene   VrstaUpozorenja = "dugo_bez_razmjene"   // Kad: zadnja uspješna razmjena
	UpozorenjeNijeClan          VrstaUpozorenja = "nije_clan"           // Racunalo, Clanstvo
	UpozorenjeNeOdgovara        VrstaUpozorenja = "ne_odgovara"         // Racunalo, Broj pokušaja, Kad zadnji odgovor (nula: nikad)
	UpozorenjeBezAdrese         VrstaUpozorenja = "bez_adrese"          // Racunalo
	UpozorenjeDrugiProgram      VrstaUpozorenja = "drugi_program"       // Racunalo, Program (njegov), Nas
	UpozorenjeProgramBezIzdanja VrstaUpozorenja = "program_bez_izdanja" // Racunalo, Nas
	UpozorenjeBezJavneAdrese    VrstaUpozorenja = "bez_javne_adrese"    // nijedno računalo nema javnu adresu
	UpozorenjeNeispravniZapisi  VrstaUpozorenja = "neispravni_zapisi"   // Broj zapisa koje razmjena ne šalje
	// rokovi članstva i ovlasti ovog računala, Do je rok
	UpozorenjeClanstvoIstjece        VrstaUpozorenja = "clanstvo_istjece"
	UpozorenjeClanstvoUPricuvi       VrstaUpozorenja = "clanstvo_u_pricuvi"
	UpozorenjeClanstvoIsteklo        VrstaUpozorenja = "clanstvo_isteklo"
	UpozorenjeClanstvoKljucaUPricuvi VrstaUpozorenja = "clanstvo_kljuca_u_pricuvi" // računalo drži ključ mreže
	UpozorenjeClanstvoKljucaIsteklo  VrstaUpozorenja = "clanstvo_kljuca_isteklo"   // računalo drži ključ mreže
	UpozorenjeOvlastIstjece          VrstaUpozorenja = "ovlast_istjece"
	UpozorenjeOvlastIstekla          VrstaUpozorenja = "ovlast_istekla"
	// drugi članovi: Racunala s rokom članstva
	UpozorenjeClanoviIstjecu  VrstaUpozorenja = "clanovi_istjecu"
	UpozorenjeClanoviUPricuvi VrstaUpozorenja = "clanovi_u_pricuvi"
	// obnovljene ovlasti za primanje: vlastita (Kad izdana, Do rok) i tuđa
	// (Racunalo, Do rok)
	UpozorenjeOvlastObnovljena         VrstaUpozorenja = "ovlast_obnovljena"
	UpozorenjeOvlastRacunalaObnovljena VrstaUpozorenja = "ovlast_racunala_obnovljena"
	// UpozorenjeTekst je gotova rečenica (Tekst), dok i ostali izvori
	// upozorenja ne postanu podatak
	UpozorenjeTekst VrstaUpozorenja = "tekst"
)

// Upozorenje je jedno upozorenje na ploči razmjene, kao podatak. Polja koja
// vrsta ne koristi ostaju prazna.
type Upozorenje struct {
	Vrsta    VrstaUpozorenja
	Racunalo string   // ime drugog računala
	Imena    []string // imena više računala
	Broj     int
	Kad, Do  time.Time
	Program  string        // izdanje programa drugog računala
	Nas      string        // izdanje programa ovog računala
	Clanstvo Nevazenje     // zašto članstvo ne vrijedi, uz UpozorenjeNijeClan
	Racunala []RokRacunala // računala s rokom, uz upozorenja o članovima
	Tekst    string        // samo uz UpozorenjeTekst
}

// RokRacunala je ime računala i rok njegova članstva
type RokRacunala struct {
	Ime string
	Do  time.Time
}

// kaoTekst su gotove rečenice kao upozorenja vrste UpozorenjeTekst
func kaoTekst(recenice []string) []Upozorenje {
	var out []Upozorenje
	for _, r := range recenice {
		out = append(out, Upozorenje{Vrsta: UpozorenjeTekst, Tekst: r})
	}
	return out
}
