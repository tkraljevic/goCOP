package odziv

import (
	"bytes"
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"testing/iotest"
)

// Letve, razine i koeficijenti u testovima su izmišljeni. Rijeka ima vrhove
// gornja i pritok, a niz nju idu srednja i donja.

func ptr[T any](x T) *T { return &x }

// pomakSati je ploha koja ulaz prenosi nepromijenjen, uz kašnjenje do 3 sata:
// osnovica ima po jednu funkciju za svaki sat.
func pomakSati(niz string, sati int, puta float64) Ploha {
	u := Ploha{Niz: niz, Razine: []float64{0, 100, 400}, Osnovica: "sat_po_sat"}
	for _, r := range u.Razine {
		k := make([]float64, 4)
		k[sati] = puta * r
		u.Koeficijenti = append(u.Koeficijenti, k)
	}
	return u
}

func jednaka(redaka, stupaca int, v float64) [][]float64 {
	m := make([][]float64, redaka)
	for i := range m {
		m[i] = make([]float64, stupaca)
		for j := range m[i] {
			m[i][j] = v
		}
	}
	return m
}

func primjerRegresije(niz string) Regresija {
	return Regresija{
		Znacajke: []Znacajka{
			{Ime: "promjena", Mjerilo: 1, Clanovi: []Clan{{Niz: niz, SrednjakSat: 1, Tezina: 1}, {Niz: niz, PomakSat: 3, SrednjakSat: 1, Tezina: -1}}},
			{Ime: "kisa_sutra", Mjerilo: 1, Clanovi: []Clan{{Niz: "kisa_x", PomakSat: -24, SrednjakSat: 1, Tezina: 1}}},
		},
		PoSatu: []RegresijaSata{{SatUTC: 0, Sredine: []float64{0, 2}, Odstupanja: []float64{5, 3}, Koeficijenti: jednaka(48, 3, 0.1)}},
	}
}

// primjerVrha koristi sve dijelove vrha: dnevni dio, tlo, uzvodne postaje, oblik
// dana i drugi račun za veliku vodu, koji čita i elektranu.
func primjerVrha() Vrh {
	izvor := Znacajka{Ime: "izvor_sad", Skupina: "izvor", Mjerilo: 1, Clanovi: []Clan{{Niz: "izvor", PomakSat: 1, SrednjakSat: 1, Tezina: 1}}}
	elektrana := Znacajka{Ime: "elektrana_sad", Skupina: "elektrana", Mjerilo: 1, Clanovi: []Clan{{Niz: "elektrana", PomakSat: 2, SrednjakSat: 1, Tezina: 1}}}
	satni := func(uz ...Znacajka) Regresija {
		g := primjerRegresije("pritok")
		g.Znacajke, g.OblikDana = append(g.Znacajke, uz...), 2
		n := len(g.Znacajke)
		g.PoSatu[0] = RegresijaSata{SatUTC: 0, Sredine: make([]float64, n), Odstupanja: jednaka(1, n, 1)[0], Koeficijenti: jednaka(48, n+1, 0.1),
			Oblik: make([]float64, 48), Tezine: []float64{0.5}}
		return g
	}
	return Vrh{Letva: "pritok", Dno: ptr(0.0), StarostSat: 3, PremostiSat: 24, Satni: satni(izvor),
		Uzvodne: []Uzvodna{{Niz: "izvor"}, {Niz: "elektrana", RitamElektrane: true}},
		Dnevni: &Dnevni{
			Razina: "z", LomoviSat: []int{24, 36},
			Znacajke: []Znacajka{
				{Ime: "z", Mjerilo: 1, Clanovi: []Clan{{Niz: "pritok", SrednjakSat: 24, Korijen: true, Tezina: 1}}},
				{Ime: "izvor_1", Skupina: "izvor", Mjerilo: 1, Clanovi: []Clan{{Niz: "izvor", PomakSat: 1, SrednjakSat: 24, Tezina: 1}}},
				{Ime: "elektrana_1", Skupina: "elektrana", Mjerilo: 1, Clanovi: []Clan{{Niz: "elektrana", PomakSat: 2, SrednjakSat: 24, Tezina: 1}}},
				{Ime: "tlo", Mjerilo: 1, Tlo: &TloZnacajke{Niz: "kisa_x", Sredina: 0.2}},
			},
			PoSatu: []DnevniSata{{SatUTC: 0, Granica: 7, Ispod: jednaka(2, 5, 0.02), Iznad: jednaka(2, 5, 0.03),
				Dopune: []Dopuna{{Skupina: "izvor", Postoje: []string{"elektrana"}, Iz: []string{"z", "elektrana_1"}, Koeficijenti: jednaka(1, 3, 0.4)}}}},
		},
		VelikaVoda: &VelikaVoda{Od: 70, Do: 80, Racuni: []Regresija{satni(izvor, elektrana)}},
	}
}

// primjer su parametri koji koriste sve dijelove oblika.
func primjer() *Parametri {
	filtar := Filtar{SumPomaka: 0.01, Prigusenje: 0.9, SumBrzog: 0.5, SumMjerenja: 0.1}
	return &Parametri{
		Oblik: Oblik, Inacica: "izmišljena", UcenoDo: "2001-12-31", DosegSat: 48, RokLetve: 5, RokOstatka: 10,
		Nizovi: []Niz{
			{Ime: "gornja", Mjera: MjeraVodostaj, PremostiSat: 4}, {Ime: "srednja", Mjera: MjeraVodostaj, PremostiSat: 4},
			{Ime: "donja", Mjera: MjeraVodostaj, PremostiSat: 4}, {Ime: "pritok", Mjera: MjeraProtok, PremostiSat: 4},
			{Ime: "izvor", Mjera: MjeraProtok, DrziSat: 6}, {Ime: "elektrana", Mjera: MjeraProtok, DrziSat: 6, NulaJeRupa: true}, {Ime: "kisa_x", Mjera: MjeraKisa},
		},
		Osnovice: map[string][][]float64{"sat_po_sat": {{1, 0, 0, 0}, {0, 1, 0, 0}, {0, 0, 1, 0}, {0, 0, 0, 1}}},
		Cvorovi: []Cvor{
			{Ime: "donja", Letva: "donja", Glavni: pomakSati("srednja", 1, 1), Dodatni: ptr(pomakSati("pritok", 0, 0.5)), Filtar: filtar,
				Uvjetni: &UvjetniUlaz{Ploha: pomakSati("pritok", 0, 1), Prag: 1000, Tezina: Tezina{Niz: "gornja", Jedan: 300, Nula: 200}}},
			{Ime: "donja_rezerva", Letva: "donja", Glavni: pomakSati("gornja", 3, 1), Filtar: filtar},
			{Ime: "srednja", Letva: "srednja", Glavni: pomakSati("gornja", 2, 1), Dodatni: ptr(pomakSati("kisa_x", 0, 1)), Filtar: filtar},
		},
		Lanac:          []Karika{{Letva: "donja", Cvor: "donja", Rezerve: []string{"donja_rezerva"}}, {Letva: "srednja", Cvor: "srednja"}},
		Vrhovi:         []Vrh{{Letva: "gornja", Satni: primjerRegresije("gornja")}, primjerVrha()},
		RezervniVrhovi: []Vrh{{Letva: "srednja", Satni: primjerRegresije("srednja")}},
		Tlo:            []Tlo{{Niz: "kisa_x", Kapacitet: 100, Od: "1972-09-26", Zaliha: 50, Isparavanje: jednaka(1, 366, 2)[0]}},
		Umjeravanje:    []Umjeravanje{{Niz: "kisa_x", Stalno: []float64{0, 1}, Nagib: []float64{1, 0.8}}},
		Popuna: &Popuna{RokSat: 20, DavateljiOd: "1970-01-01", Letve: []PopunaLetve{{Letva: "srednja", Razina: "srednja", PogreskaCvora: []Pogreska{{6, 1}, {12, 2}},
			Davatelji: []Davatelj{{Niz: "donja", KasnjenjeSat: 0, Spori: 1, Brzi: 0.7, Pogreska: []Pogreska{{6, 2}, {12, 3}}}}}}},
	}
}

func zapis(t *testing.T, p *Parametri) []byte {
	t.Helper()
	b, err := json.Marshal(p)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func TestUcitajCijeliOblik(t *testing.T) {
	m, err := Ucitaj(bytes.NewReader(zapis(t, primjer())))
	if err != nil {
		t.Fatal(err)
	}
	if m.Inacica() != "izmišljena" || m.Doseg() != 48 || m.Proslost() != 3+5 {
		t.Errorf("inačica %q, doseg %d, prošlost %d", m.Inacica(), m.Doseg(), m.Proslost())
	}
	if l := strings.Join(m.Letve(), " "); l != "srednja donja" {
		t.Errorf("letve se računaju redom %q, a donja čita srednju", l)
	}
}

func TestUcitajOdbijaNeispravanZapis(t *testing.T) {
	cijeli := string(zapis(t, primjer()))
	for ime, x := range map[string]struct{ zapis, poruka string }{
		"nepoznato polje":   {strings.Replace(cijeli, `"oblik":1`, `"oblik":1,"novost":2`, 1), "novost"},
		"prazna vrijednost": {strings.Replace(cijeli, `"sum_brzog":0.5`, "\n"+`"sum_brzog":null`, 1), "u 2. retku stoji prazna vrijednost"},
		"prekinut zapis":    {cijeli[:len(cijeli)/2], "ispravan JSON"},
		"zarez viška":       {strings.Replace(cijeli, ",", ",,", 1), "neispravan JSON"},
		"kriva vrsta":       {strings.Replace(cijeli, `"doseg_h":48`, `"doseg_h":"dva dana"`, 1), "nisu ispravan JSON"},
		"višak na kraju":    {cijeli + `{"oblik":1}`, "poslije kraja"},
	} {
		if _, err := Ucitaj(strings.NewReader(x.zapis)); err == nil || !strings.Contains(err.Error(), x.poruka) {
			t.Errorf("%s: greška %v, a treba spomenuti %q", ime, err, x.poruka)
		}
	}
	if _, err := Ucitaj(iotest.ErrReader(errors.New("disk"))); err == nil || !strings.Contains(err.Error(), "disk") {
		t.Errorf("greška čitanja se ne vidi: %v", err)
	}
}

func TestProvjeraParametara(t *testing.T) {
	vrh := func(p *Parametri) *Vrh { return &p.Vrhovi[1] }
	for _, x := range []struct {
		poruka string
		kvari  func(p *Parametri)
	}{
		{"zna čitati oblik 1", func(p *Parametri) { p.Oblik = 2 }},
		{"nema imena inačice", func(p *Parametri) { p.Inacica = "" }},
		{"nije cijeli broj dana", func(p *Parametri) { p.DosegSat = 50 }},
		{"rok letve", func(p *Parametri) { p.RokLetve = 0 }},
		{"lanac nema nijednu", func(p *Parametri) { p.Lanac = nil }},
		{"naveden dvaput", func(p *Parametri) { p.Nizovi[1].Ime = "gornja" }},
		{"nepoznatu mjeru", func(p *Parametri) { p.Nizovi[0].Mjera = "m" }},
		{"ne mogu biti negativni", func(p *Parametri) { p.Nizovi[0].PremostiSat = -1 }},
		{"ili premošćuje ili drži", func(p *Parametri) { p.Nizovi[0].DrziSat = 2 }},
		{"osnovica prazna je prazna", func(p *Parametri) { p.Osnovice["prazna"] = nil }},
		{"u 2. retku je 1 brojeva", func(p *Parametri) { p.Osnovice["zzz"] = [][]float64{{1, 0}, {1}} }},
		{"čvor \"donja\" nema ime", func(p *Parametri) { p.Cvorovi[1].Ime = "donja" }},
		{"letva \"kisa_x\" nije među", func(p *Parametri) { p.Cvorovi[0].Letva = "kisa_x" }},
		{"ulaz \"nema\" nije među", func(p *Parametri) { p.Cvorovi[0].Glavni.Niz = "nema" }},
		{"dodatni ulaz: letva čita samu sebe", func(p *Parametri) { p.Cvorovi[0].Dodatni.Niz = "donja" }},
		{"osnovica \"nema\" ne postoji", func(p *Parametri) { p.Cvorovi[0].Glavni.Osnovica = "nema" }},
		{"dvije razine", func(p *Parametri) { p.Cvorovi[0].Glavni.Razine = []float64{1} }},
		{"razine ne rastu (3. mjesto)", func(p *Parametri) { p.Cvorovi[0].Glavni.Razine[2] = 100 }},
		{"redaka je 2, a treba ih 3", func(p *Parametri) { p.Cvorovi[0].Glavni.Koeficijenti = p.Cvorovi[0].Glavni.Koeficijenti[:2] }},
		{"u 2. retku je neispravan broj", func(p *Parametri) { p.Cvorovi[0].Glavni.Koeficijenti[1][0] = nan }},
		{"uvjetni ulaz: osnovica", func(p *Parametri) { p.Cvorovi[0].Uvjetni.Osnovica = "nema" }},
		{"ili niz ili dan", func(p *Parametri) { p.Cvorovi[0].Uvjetni.Tezina.NajveciDan = ptr(5.0) }},
		{"ili niz ili dan", func(p *Parametri) { p.Cvorovi[0].Uvjetni.Tezina.Niz = "" }},
		{"prag ili težina", func(p *Parametri) { p.Cvorovi[0].Uvjetni.Prag = nan }},
		{"prag ili težina", func(p *Parametri) { p.Cvorovi[0].Uvjetni.Tezina = Tezina{NajveciDan: &nan} }},
		{"po nizu \"kisa_x\" nema smisla", func(p *Parametri) { p.Cvorovi[0].Uvjetni.Tezina.Niz = "kisa_x" }},
		{"po nizu \"gornja\" nema smisla", func(p *Parametri) { p.Cvorovi[0].Uvjetni.Tezina.Nula = 300 }},
		{"u lancu je krug", func(p *Parametri) {
			p.Cvorovi[2].Uvjetni = &UvjetniUlaz{Ploha: pomakSati("pritok", 0, 1), Tezina: Tezina{Niz: "donja", Nula: 1}}
		}},
		{"filtar ima neispravan broj", func(p *Parametri) { p.Cvorovi[0].Filtar.SumPomaka = nan }},
		{"veći od nule", func(p *Parametri) { p.Cvorovi[0].Filtar.SumMjerenja = 0 }},
		{"nije između 0 i 1", func(p *Parametri) { p.Cvorovi[0].Filtar.Prigusenje = 1 }},
		{"traži čvor \"nema\"", func(p *Parametri) { p.Lanac[0].Rezerve[0] = "nema" }},
		{"čvor srednja računa letvu srednja", func(p *Parametri) { p.Lanac[0].Cvor = "srednja" }},
		{"je u lancu dvaput", func(p *Parametri) { p.Lanac = append(p.Lanac, p.Lanac[0]) }},
		{"i vrh i karika", func(p *Parametri) { p.Vrhovi[0].Letva = "donja" }},
		{"nema ni vrha ni čvora", func(p *Parametri) { p.Vrhovi = p.Vrhovi[1:] }},
		{"u lancu je krug: donja, srednja", func(p *Parametri) { p.Cvorovi[2].Glavni.Niz = "donja" }},
		{"rezervni vrh gornja nije letva lanca", func(p *Parametri) { p.RezervniVrhovi[0].Letva = "gornja" }},
		{"vrh pritok je naveden dvaput", func(p *Parametri) { p.Vrhovi = append(p.Vrhovi, *vrh(p)) }},
		{"letva nije među nizovima", func(p *Parametri) { vrh(p).Letva = "nema" }},
		{"dno je neispravan", func(p *Parametri) { vrh(p).Dno = &nan }},
		{"uzvodna postaja \"nema\"", func(p *Parametri) { vrh(p).Uzvodne[0].Niz = "nema" }},
		{"starost zadnjeg sata", func(p *Parametri) { vrh(p).StarostSat = 6 }},
		{"premošćivanje ne može", func(p *Parametri) { vrh(p).PremostiSat = -1 }},
		{"nije na popisu uzvodnih", func(p *Parametri) { vrh(p).Uzvodne = vrh(p).Uzvodne[1:] }},
		{"smije samo kad je voda velika", func(p *Parametri) { vrh(p).Satni.Znacajke[0].Skupina = "elektrana" }},
		{"značajka \"promjena\" nema ime ili", func(p *Parametri) { vrh(p).Satni.Znacajke[1].Ime = "promjena" }},
		{"mjerilo nije veće od nule", func(p *Parametri) { vrh(p).Satni.Znacajke[0].Mjerilo = 0 }},
		{"niz \"nema\" ne postoji", func(p *Parametri) { vrh(p).Satni.Znacajke[0].Clanovi[0].Niz = "nema" }},
		{"barem 1 h", func(p *Parametri) { vrh(p).Satni.Znacajke[0].Clanovi[0].SrednjakSat = 0 }},
		{"to smije samo kiša", func(p *Parametri) { vrh(p).Satni.Znacajke[0].Clanovi[0].PomakSat = -1 }},
		{"kišu izvan dosega", func(p *Parametri) { vrh(p).Satni.Znacajke[1].Clanovi[0].PomakSat = -72 }},
		{"težina niza pritok", func(p *Parametri) { vrh(p).Satni.Znacajke[0].Clanovi[0].Tezina = nan }},
		{"sredine i odstupanja", func(p *Parametri) { vrh(p).Satni.PoSatu[0].Odstupanja[0] = 0 }},
		{"redaka je 47, a treba ih 48", func(p *Parametri) { vrh(p).Satni.PoSatu[0].Koeficijenti = jednaka(47, 4, 0) }},
		{"ni za jedan sat izdanja", func(p *Parametri) { vrh(p).Satni.PoSatu = nil }},
		{"sat izdanja 24", func(p *Parametri) { vrh(p).Satni.PoSatu[0].SatUTC = 24 }},
		{"nema smisla", func(p *Parametri) { vrh(p).Satni.PoSatu[0].Dopune = []Dopuna{{Skupina: "elektrana"}} }},
		{"oblik dana ne može", func(p *Parametri) { vrh(p).Satni.OblikDana = -1 }},
		{"oblik dana treba 48", func(p *Parametri) { vrh(p).Satni.PoSatu[0].Oblik = nil }},
		{"dnevni dio nije učen za iste", func(p *Parametri) { vrh(p).Dnevni.PoSatu[0].SatUTC = 12 }},
		{"za veliku vodu nije učen za iste", func(p *Parametri) { vrh(p).VelikaVoda.Racuni[0].PoSatu[0].SatUTC = 12 }},
		{"velika voda: granice udjela", func(p *Parametri) { vrh(p).VelikaVoda.Do = 70 }},
		{"velika voda, 1. račun: izdanje u 0 h", func(p *Parametri) { vrh(p).VelikaVoda.Racuni[0].PoSatu[0].Sredine = nil }},
		{"tlo \"kisa_y\" nije opisano", func(p *Parametri) { vrh(p).Dnevni.Znacajke[3].Tlo.Niz = "kisa_y" }},
		{"stanje tla ima neispravan", func(p *Parametri) { vrh(p).Dnevni.Znacajke[3].Tlo.PrijeDana = -1 }},
		{"\"pritok\" nije niz kiše ili", func(p *Parametri) { p.Tlo[0].Niz = "pritok" }},
		{"tlo: \"kisa_x\" nije niz kiše ili je naveden dvaput", func(p *Parametri) { p.Tlo = append(p.Tlo, p.Tlo[0]) }},
		{"dan od kojeg se računa", func(p *Parametri) { p.Tlo[0].Od = "jučer" }},
		{"od nule do kapaciteta", func(p *Parametri) { p.Tlo[0].Zaliha = 101 }},
		{"isparavanje treba 366", func(p *Parametri) { p.Tlo[0].Isparavanje = nil }},
		{"isparavanje treba 366 brojeva, a nijedan ne može biti negativan", func(p *Parametri) { p.Tlo[0].Isparavanje[59] = -1 }},
		{"dnevni dio: značajka z: nema članova", func(p *Parametri) { vrh(p).Dnevni.Znacajke[0].Clanovi = nil }},
		{"značajka razine \"nema\"", func(p *Parametri) { vrh(p).Dnevni.Razina = "nema" }},
		{"lomova popravka treba biti 2", func(p *Parametri) { vrh(p).Dnevni.LomoviSat = []int{24, 60} }},
		{"lomova popravka treba biti 2, po redu", func(p *Parametri) { vrh(p).Dnevni.LomoviSat = []int{36, 24} }},
		{"dnevni dio privlači dane od drugoga", func(p *Parametri) {
			p.DosegSat, vrh(p).Dnevni.LomoviSat, p.Vrhovi = 24, []int{12}, p.Vrhovi[1:]
		}},
		{"granica je neispravan", func(p *Parametri) { vrh(p).Dnevni.PoSatu[0].Granica = nan }},
		{"ispod granice", func(p *Parametri) { vrh(p).Dnevni.PoSatu[0].Ispod = nil }},
		{"iznad granice", func(p *Parametri) { vrh(p).Dnevni.PoSatu[0].Iznad = nil }},
		{"treba 1 težina", func(p *Parametri) { vrh(p).Satni.PoSatu[0].Tezine[0] = 1.2 }},
		{"čita značajku \"izvor_1\" koje tada nema", func(p *Parametri) { vrh(p).Dnevni.PoSatu[0].Dopune[0].Iz[0] = "izvor_1" }},
		{"dopuna za izvor: redaka", func(p *Parametri) { vrh(p).Dnevni.PoSatu[0].Dopune[0].Koeficijenti = nil }},
		{"dopuna za izvor kad postoje [elektrana] navedena je dvaput", func(p *Parametri) {
			d := &vrh(p).Dnevni.PoSatu[0].Dopune
			*d = append(*d, (*d)[0])
		}},
		{"dopuna za izvor: postaja \"elektrna\" nije na popisu ili je navedena dvaput", func(p *Parametri) { vrh(p).Dnevni.PoSatu[0].Dopune[0].Postoje[0] = "elektrna" }},
		{"\"elektrana\" nije na popisu ili je navedena dvaput", func(p *Parametri) {
			vrh(p).Dnevni.PoSatu[0].Dopune[0].Postoje = []string{"elektrana", "elektrana"}
		}},
		{"\"kisa_x\" je navedena dvaput", func(p *Parametri) { p.Umjeravanje = append(p.Umjeravanje, p.Umjeravanje[0]) }},
		{"\"gornja\" nije niz kiše", func(p *Parametri) { p.Umjeravanje[0].Niz = "gornja" }},
		{"treba po 2 brojeva", func(p *Parametri) { p.Umjeravanje[0].Nagib = []float64{1} }},
		{"popuna: rok", func(p *Parametri) { p.Popuna.RokSat = 0 }},
		{"nije ispravan", func(p *Parametri) { p.Popuna.DavateljiOd = "jučer" }},
		{"popuna letve nema", func(p *Parametri) { p.Popuna.Letve[0].Letva = "nema" }},
		{"popuna letve kisa_x", func(p *Parametri) { p.Popuna.Letve[0].Letva = "kisa_x" }},
		{"popuna letve srednja: navedena je dvaput", func(p *Parametri) { p.Popuna.Letve = append(p.Popuna.Letve, p.Popuna.Letve[0]) }},
		{"popuna letve srednja: pogreška treba barem dva", func(p *Parametri) { p.Popuna.Letve[0].PogreskaCvora = []Pogreska{{6, 1}} }},
		{"davatelj donja: pogreška treba barem dva", func(p *Parametri) { p.Popuna.Letve[0].Davatelji[0].Pogreska = nil }},
		{"davatelj donja: 1. pogreška", func(p *Parametri) { p.Popuna.Letve[0].Davatelji[0].Pogreska[0].Iznos = 0 }},
		{"davatelj donja: 1. pogreška", func(p *Parametri) { p.Popuna.Letve[0].Davatelji[0].Pogreska[0].Sati = 0 }},
		{"razina \"pritok\" nije niz vodostaja", func(p *Parametri) { p.Popuna.Letve[0].Razina = "pritok" }},
		{"2. pogreška po trajanju", func(p *Parametri) { p.Popuna.Letve[0].PogreskaCvora[1].Sati = 6 }},
		{"davatelj \"pritok\" nije", func(p *Parametri) { p.Popuna.Letve[0].Davatelji[0].Niz = "pritok" }},
		{"neispravno kašnjenje ili omjer", func(p *Parametri) { p.Popuna.Letve[0].Davatelji[0].KasnjenjeSat = -1 }},
		{"davatelj donja: 1. pogreška", func(p *Parametri) { p.Popuna.Letve[0].Davatelji[0].Pogreska[0].Iznos = -1 }},
	} {
		p := primjer()
		x.kvari(p)
		if _, err := pripremi(p); err == nil || !strings.Contains(err.Error(), x.poruka) {
			t.Errorf("treba %q, a javlja: %v", x.poruka, err)
		}
	}
}

func TestStoNijeObavezno(t *testing.T) {
	for ime, mijenja := range map[string]func(p *Parametri){
		"popuna": func(p *Parametri) { p.Popuna = nil },
		"razina letve koju ne popunjava druga letva": func(p *Parametri) {
			p.Popuna.Letve = []PopunaLetve{{Letva: "pritok", PogreskaCvora: []Pogreska{{6, 1}, {12, 2}}}}
		},
	} {
		p := primjer()
		mijenja(p)
		if _, err := pripremi(p); err != nil {
			t.Errorf("%s: %v", ime, err)
		}
	}
}
