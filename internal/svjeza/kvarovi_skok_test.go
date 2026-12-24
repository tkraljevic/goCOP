package svjeza

import (
	"context"
	"database/sql"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"gocop/internal/arhiva"
	"gocop/internal/db"
	"gocop/internal/javnivodostaji"
	"gocop/internal/ledger"
	"gocop/internal/models"
	"gocop/internal/plato"
	"gocop/internal/prognoza"
	"gocop/internal/repository"
)

// Svi brojevi u ovim provjerama su izmišljeni.

// skokoviSita daje ulaganju pravilo skoka kakvo ima prognoza, uz letvu koja
// nikad nije bila iznad 700 cm.
func skokoviSita(u *Ulagac) {
	sito := prognoza.NovoSito(u.Baza, nil, nil).SGranicom(func(context.Context, string) (models.GranicaLetve, bool) {
		return models.GranicaLetve{Cm: 700 + models.IznadNajvisegCm}, true
	})
	u.Skokovi = func(letva string, od, do time.Time) (SudSkoka, error) {
		return sito.Skokovi(context.Background(), letva, od, do)
	}
}

// Letva isti sat zna imati iz dva izvora, kad ih preuzmu dva računala. Redak
// skoka dobije samo niz čije je očitanje krivo: dobro iz drugog izvora ostaje
// u arhivi, a krivo ne ostaje zato što je prvi izvor bio dobar.
func TestSkokSamoKrivogIzvora(t *testing.T) {
	for _, s := range []struct {
		ime              string
		hv, geolux       map[int]int // krive vrijednosti po satu; inače je 300
		pomak            time.Duration
		hvKvar, luxKvar  []string
		spoj             []string
		vodostajaUPopisu int
	}{
		{"prvi kriv", map[int]int{10: 440}, nil, 0, []string{"09=440"}, nil, zapisiSati(0, 22, 300), 1},
		{"drugi kriv", nil, map[int]int{10: 440}, 0, nil, []string{"09=440"}, zapisiSati(0, 22, 300), 1},
		{"drugi izvan punog sata, iznad granice", nil, map[int]int{10: 1900, 11: 1900, 12: 1900}, 5 * time.Minute,
			nil, []string{"09=1900", "10=1900", "11=1900"}, zapisiSati(0, 22, 300), 1},
	} {
		u, koren := cvor(t)
		skokoviSita(u)
		for h := 1; h < 24; h++ {
			for _, i := range []struct {
				podrijetlo string
				krivi      map[int]int
				pomak      time.Duration
			}{{javnivodostaji.Podrijetlo, s.hv, 0}, {javnivodostaji.PodrijetloHidroView, s.geolux, s.pomak}} {
				cm, kriv := i.krivi[h]
				if !kriv {
					cm = 300
				}
				upisi(t, u, "proba", i.podrijetlo, zg(2026, 11, 24, h).Add(i.pomak), cm, nil, nil, "")
			}
		}
		if _, err := u.Ulozi(zg(2026, 11, 25, 0).Add(10*time.Minute), true, false); err != nil {
			t.Fatal(err)
		}
		v := vrijednostiArhive(t, koren, "proba")
		if !slices.Equal(v["hv-uzivo-kvar"], s.hvKvar) || !slices.Equal(v["geolux-uzivo-kvar"], s.luxKvar) || !slices.Equal(slices.Compact(v["spoj"]), s.spoj) {
			t.Errorf("%s: %v", s.ime, v)
		}
		if popis := popisPrograma(t, koren); len(popis) != s.vodostajaUPopisu {
			t.Errorf("%s: popis %+v", s.ime, popis)
		}
	}
}

// Izvor zna isti sat dati u puni sat i još jednom nekoliko minuta poslije. U
// arhivu ide samo očitanje punog sata, pa krivo očitanje poslije njega ne
// izdvaja dobro.
func TestSkokMimoPunogSata(t *testing.T) {
	u, koren := cvor(t)
	skokoviSita(u)
	for h := 1; h < 24; h++ {
		upisi(t, u, "proba", javnivodostaji.Podrijetlo, zg(2026, 11, 24, h), 300, nil, nil, "")
	}
	upisi(t, u, "proba", javnivodostaji.Podrijetlo, zg(2026, 11, 24, 10).Add(5*time.Minute), 1900, nil, nil, "")
	ulozi(t, u, 25)
	if v := vrijednostiArhive(t, koren, "proba"); !slices.Equal(v["spoj"], zapisiSati(0, 22, 300)) || len(popisPrograma(t, koren)) > 0 {
		t.Errorf("arhiva %v, popis %+v", v["spoj"], popisPrograma(t, koren))
	}
}

// Sudi se o vodostaju koji uzima prognoza. Kad je vrijednost uređaja
// ispravljena po ručnom očitanju, to je ispravljena: krivih 440 uz ispravljenih
// 300 nije skok, pa sat ostaje u arhivi s ispravljenim vodostajem.
func TestSkokGledaIspravljenVodostaj(t *testing.T) {
	u, koren := cvor(t)
	skokoviSita(u)
	for h := 1; h < 24; h++ {
		var sirovo *int
		if h == 10 {
			sirovo = new(int)
			*sirovo = 440
		}
		upisi(t, u, "proba", javnivodostaji.Podrijetlo, zg(2026, 11, 24, h), 300, sirovo, nil, "")
	}
	if _, err := u.Ulozi(zg(2026, 11, 25, 0).Add(10*time.Minute), true, false); err != nil {
		t.Fatal(err)
	}
	v := vrijednostiArhive(t, koren, "proba")
	if popis := popisPrograma(t, koren); len(popis) != 0 || !slices.Equal(v["spoj"], zapisiSati(0, 22, 300)) || !slices.Contains(v["hv-uzivo"], "09=440") {
		t.Errorf("popis %+v, arhiva %v", popis, v)
	}
}

// sudZadani ne uzima vodostaje zadanog sata.
type sudZadani struct {
	sat    time.Time
	greska error
}

func (s *sudZadani) sud(string, time.Time, time.Time) (SudSkoka, error) { return s, s.greska }

func (s *sudZadani) Odbacuje(kad time.Time, _ float64) bool {
	return kad.Truncate(time.Hour).Equal(s.sat)
}

// Vrijednosti koje prognoza ne uzima zbog pravila skoka ne ulaze ni u
// arhivu, a s njima ni protok istog sata: lažan skok (5 h), vrijednost iznad
// gornje granice (9 i 10 h), rast s dna poslije ispada (17 do 19 h) i
// vrijednost koja još čeka iduće očitanje (23 h). Kad je iduće potvrdi, sat
// se vrati u arhivu.
func TestSkokNeUlaziUArhivu(t *testing.T) {
	u, koren := cvor(t)
	skokoviSita(u)
	uredjaj := func(kad time.Time, cm int) {
		protok := float64(1000 + cm)
		upisi(t, u, "proba", javnivodostaji.Podrijetlo, kad, cm, nil, &protok, "")
	}
	krivi := map[int]int{5: 650, 9: 1900, 10: 1950, 17: -200, 18: -60, 19: 60, 23: 480}
	var dobri, izbaceni []string
	for h := range 24 {
		cm, kriv := krivi[h]
		if !kriv {
			cm = 300
		}
		if h >= 12 && h <= 16 {
			continue // ispad
		}
		uredjaj(zg(2026, 11, 24, h), cm)
		zapis := zapisiSati((h+23)%24, (h+23)%24, cm)
		if kriv {
			izbaceni = append(izbaceni, zapis...)
		} else {
			dobri = append(dobri, zapis...)
		}
	}
	if _, err := u.Ulozi(zg(2026, 11, 25, 0).Add(5*time.Minute), true, false); err != nil {
		t.Fatal(err)
	}
	v := vrijednostiArhive(t, koren, "proba")
	if !slices.Equal(v["spoj"], dobri) || !slices.Equal(v["hv-uzivo"], dobri) || !slices.Equal(v["hv-uzivo-kvar"], izbaceni) {
		t.Errorf("arhiva %v\nželim spoj %v, a izdvojeno %v", v, dobri, izbaceni)
	}
	var velicine []string
	for _, k := range popisPrograma(t, koren) {
		if k.Razlog != arhiva.RazlogSkok || k.Izvor != "hv-uzivo" || k.Do == nil {
			t.Errorf("redak %+v", k)
		}
		velicine = append(velicine, k.Velicina+" "+k.Od.In(models.Zagreb).Format("15:04")+"–"+k.Do.In(models.Zagreb).Format("15:04"))
	}
	want := []string{"04:30–05:29", "08:30–10:29", "16:30–19:29", "22:30–23:29"}
	for i, s := range want[:len(want):len(want)] {
		want[i] = "protok " + s
		want = append(want, "vodostaj "+s)
	}
	if !slices.Equal(velicine, want) {
		t.Errorf("popis %v\nželim %v", velicine, want)
	}

	// iduća očitanja potvrde vrijednost iz 23 h: sat se vraća u arhivu
	uredjaj(zg(2026, 11, 25, 0), 485)
	uredjaj(zg(2026, 11, 25, 1), 485)
	if iz, err := u.Ulozi(zg(2026, 11, 26, 1), true, false); err != nil || !slices.Equal(iz.Kvarovi, []string{"proba"}) {
		t.Fatalf("potvrđena vrijednost: %v %v", iz.Kvarovi, err)
	}
	v = vrijednostiArhive(t, koren, "proba")
	if want := slices.Concat(dobri, []string{"22=480", "23=485", "00=485"}); !slices.Equal(v["spoj"], want) {
		t.Errorf("potvrđena vrijednost nije u arhivi: %v", v["spoj"])
	}
}

// skokoviPopisa su retci skokova koji ostaju u popisu poslije noći u kojoj
// je uložena cijela letva „proba”, a u popisu su bili stari.
func skokoviPopisa(t *testing.T, u *Ulagac, sada time.Time, stari []arhiva.KvarPrograma) ([]arhiva.KvarPrograma, error) {
	t.Helper()
	if err := arhiva.PisiKvarovePrograma(u.Koren, stari); err != nil {
		t.Fatal(err)
	}
	ulaze, err := u.ocitanja("proba", time.Unix(0, 0), sada)
	if err != nil {
		return retciSkokova([]string{"proba"}, stari, nil), err
	}
	var iz Ishod
	err = u.izracunajSkokove("proba", ulaze, sada, &iz)
	return retciSkokova([]string{"proba"}, stari, iz.skokovi), err
}

// Redak skoka stariji od razdoblja koje se računa ostaje, a noviji se piše
// iznova. Kad se skokovi letve ne daju izračunati, ili letva noćas nije
// uložena, svi njezini retci ostaju, a greška se javi.
func TestRetciSkokovaPoNocima(t *testing.T) {
	u, _ := letvaSDvaIzvora(t)
	redak := func(letva, izvor, razlog string, od time.Time) arhiva.KvarPrograma {
		do := od.Add(59 * time.Minute)
		return arhiva.KvarPrograma{Letva: letva, Izvor: izvor, Velicina: "vodostaj", Od: od, Do: &do, Razlog: razlog}
	}
	sada := zg(2026, 11, 21, 5)
	pocetak := sada.AddDate(0, 0, -DanaKvarova)
	star, rubni := redak("proba", "hv-uzivo", arhiva.RazlogSkok, pocetak.Add(-31*time.Minute)), redak("proba", "hv-uzivo", arhiva.RazlogSkok, pocetak.Add(-30*time.Minute))
	drugaLetva := redak("druga", "hv-uzivo", arhiva.RazlogSkok, zg(2026, 11, 20, 3))
	stari := []arhiva.KvarPrograma{star, rubni, drugaLetva, redak("proba", "hv-uzivo", arhiva.RazlogSusjed, pocetak), redak("proba", "letva-hv", arhiva.RazlogSkok, pocetak)}
	provjeri := func(kada string, want ...arhiva.KvarPrograma) {
		t.Helper()
		out, err := skokoviPopisa(t, u, sada, stari)
		if (err != nil) != strings.HasPrefix(kada, "greška") || !slices.EqualFunc(out, want, arhiva.KvarPrograma.IstiUPopisu) {
			t.Errorf("%s: %+v (%v)\nželim %+v", kada, out, err, want)
		}
	}
	provjeri("bez pravila skoka", star, rubni, drugaLetva)
	p := &sudZadani{greska: errors.New("baza zauzeta")}
	u.Skokovi = p.sud
	provjeri("greška pravila skoka", star, rubni, drugaLetva)
	p.greska = nil
	provjeri("bez skoka", drugaLetva, star)
	p.sat = zg(2026, 11, 20, 13)
	out, err := skokoviPopisa(t, u, sada, stari)
	if err != nil || len(out) != 5 || out[2].Izvor != "hv-uzivo" || out[3].Velicina != "protok" || out[4].Izvor != "geolux-uzivo" ||
		out[4].Napomena != napomenaSkoka || !out[4].Od.Equal(zg(2026, 11, 20, 12).Add(pola)) {
		t.Errorf("nov skok: %+v (%v)", out, err)
	}
	_ = u.Baza.Close() // namjerno zatvorena: čitanje očitanja mora javiti grešku
	provjeri("greška čitanja očitanja", star, rubni, drugaLetva)
}

// Odluka o prvom satu poslije ispada duljeg od dva dana ne mijenja se kad
// razina prije ispada izađe iz razdoblja koje se svake noći računa iznova.
// Krivih 390 cm, iza kojih su vrijednosti iznad granice, ostaje izvan arhive,
// a dobrih 255 cm, iza kojih je voda narasla na 480, ostaje u njoj.
func TestPrviSatPoslijeIspadaKrozNoci(t *testing.T) {
	for _, s := range []struct {
		ime    string
		poslje []int // vodostaj od 9. 11. u 9 h, zadnji traje
		uSpoju bool
	}{
		{"krivo", []int{390, 1400, 1400, 1400, 250}, false},
		{"dobro", []int{255, 480}, true},
	} {
		u, koren := cvor(t)
		skokoviSita(u)
		dani(t, u, "proba", javnivodostaji.Podrijetlo, zg(2026, 11, 1, 0), 250, 250, 250, 250)
		kad := zg(2026, 11, 9, 9)
		for h := range 24 * 5 {
			upisi(t, u, "proba", javnivodostaji.Podrijetlo, kad.Add(time.Duration(h)*time.Hour), s.poslje[min(h, len(s.poslje)-1)], nil, nil, "")
		}
		for _, noc := range []time.Time{zg(2026, 11, 14, 1), zg(2026, 12, 7, 1), zg(2026, 12, 9, 1), zg(2026, 12, 12, 1)} {
			if iz, err := u.Ulozi(noc, true, false); err != nil || len(iz.Preskocene) > 0 {
				t.Fatalf("%s: ulaganje %v %v", s.ime, err, iz.Preskocene)
			}
			izdvojen := slices.ContainsFunc(popisPrograma(t, koren), func(k arhiva.KvarPrograma) bool {
				return k.Razlog == arhiva.RazlogSkok && k.Velicina == "vodostaj" && !kad.Before(k.Od) && !kad.After(*k.Do)
			})
			if izdvojen == s.uSpoju {
				t.Errorf("%s, noć %s: sat izdvojen iz arhive: %v", s.ime, noc.Format("2. 1."), izdvojen)
			}
		}
	}
}

// Kad se jednu noć registar ili arhiva ne daju pročitati, gornja granica
// letve se ne zna, pa se ne zna ni koje su vrijednosti iznad nje. Letva se te
// noći ne ulaže, da krive ne uđu u arhivu. Iduću noć uloži se sve što je
// preskočeno, a krive su izdvojene.
func TestNocBezMjeraSkoka(t *testing.T) {
	u, koren := cvor(t)
	var greska error
	sito := prognoza.NovoSito(u.Baza, nil, nil).SaStrogimMjerama(func(context.Context, string) (plato.MjereSkoka, error) {
		return plato.MjereSkoka{Prag: 100, Granica: &models.GranicaLetve{Cm: 700 + models.IznadNajvisegCm}}, greska
	})
	u.Skokovi = func(letva string, od, do time.Time) (SudSkoka, error) {
		return sito.Skokovi(context.Background(), letva, od, do)
	}
	for h := range 24 * 3 { // 24., 25. i 26. 11., svaki dan krivo od 10 do 14 h
		cm := 300
		if d := h % 24; d >= 10 && d <= 14 {
			cm = 900
		}
		upisi(t, u, "proba", javnivodostaji.Podrijetlo, zg(2026, 11, 24, h), cm, nil, nil, "")
	}
	for noc, x := range []struct {
		greska error
		dana   int // koliko je dana u arhivi
	}{{nil, 1}, {errors.New("registar zauzet"), 1}, {nil, 3}} {
		greska = x.greska
		iz, err := u.Ulozi(zg(2026, 11, 25+noc, 1), true, false)
		if err != nil {
			t.Fatal(err)
		}
		if preskocena := len(iz.Preskocene) == 1 && errors.Is(iz.Preskocene[0].Greska, greska); preskocena != (greska != nil) || len(iz.Letve) != 1-len(iz.Preskocene) {
			t.Errorf("%d. noć: uložene %v, preskočene %v", noc+1, iz.Letve, iz.Preskocene)
		}
		var spoj, izdvojeno []string
		for range x.dana {
			spoj = slices.Concat(spoj, zapisiSati(23, 23, 300), zapisiSati(0, 8, 300), zapisiSati(14, 22, 300))
			izdvojeno = append(izdvojeno, zapisiSati(9, 13, 900)...)
		}
		if v := vrijednostiArhive(t, koren, "proba"); !slices.Equal(v["spoj"], spoj) || !slices.Equal(v["hv-uzivo-kvar"], izdvojeno) {
			t.Errorf("%d. noć: %v\nželim spoj %v, izdvojeno %v", noc+1, v, spoj, izdvojeno)
		}
	}
}

// Tri kriva sata izdvojena su kao skok. Poslije 40 dana operater ispravi
// srednji: on se vrati u arhivu, a susjedna dva ostaju izdvojena. Kad je i
// nova vrijednost kriva, ostaju sva tri.
func TestStariSkokVratiSeKadSeOcitanjeIspravi(t *testing.T) {
	for _, x := range []struct {
		novo   int
		spoj   []string
		izdvoj []string
	}{
		{302, append(append(zapisiSati(0, 8, 300), "10=302"), zapisiSati(12, 22, 300)...), []string{"09=1300", "11=1300"}},
		{1290, append(zapisiSati(0, 8, 300), zapisiSati(12, 22, 300)...), []string{"09=1300", "10=1290", "11=1300"}},
	} {
		u, koren := cvor(t)
		skokoviSita(u)
		protok := 900.0
		for h := 1; h < 24; h++ {
			cm := 300
			if h >= 10 && h <= 12 {
				cm = 1300
			}
			upisi(t, u, "proba", javnivodostaji.Podrijetlo, zg(2026, 11, 24, h), cm, nil, &protok, "")
		}
		izmijeni(t, u, `UPDATE readings SET created_at = ?, updated_at = ?`, zg(2026, 11, 24, 23).UTC(), zg(2026, 11, 24, 23).UTC())
		ulozi(t, u, 25)
		ulozi(t, u, 25+40)
		if v := vrijednostiArhive(t, koren, "proba"); !slices.Equal(v["hv-uzivo-kvar"], zapisiSati(9, 11, 1300)) {
			t.Fatalf("prije ispravka: %v", v)
		}
		izmijeni(t, u, `UPDATE readings SET level_cm = ?, updated_at = ? WHERE measured_at = ?`, x.novo, zg(2026, 11, 25+40, 9).UTC(), zg(2026, 11, 24, 11).UTC())
		for noc := range 2 {
			ulozi(t, u, 25+41+noc)
			v := vrijednostiArhive(t, koren, "proba")
			if !slices.Equal(v["spoj"], x.spoj) || !slices.Equal(v["hv-uzivo-kvar"], x.izdvoj) {
				t.Errorf("ispravljeno na %d: %v\nželim spoj %v, izdvojeno %v", x.novo, v, x.spoj, x.izdvoj)
			}
			if q, zelim := len(protokSpoja(t, koren)), len(x.spoj); q != zelim {
				t.Errorf("ispravljeno na %d: protok u %d sati, želim %d", x.novo, q, zelim)
			}
		}
	}
}

// Dodana napomena uz stari skok ne vraća krivu vrijednost u arhivu, ni kad bi
// je prognoza danas uzela jer susjednih očitanja u bazi više nema. Isto
// vrijedi za protok uz nju. Sat se vrati tek kad se promijeni vodostaj, i na
// očitanju s uređaja i na ispravljenom.
func TestNapomenaNeVracaStariSkok(t *testing.T) {
	kad := zg(2026, 11, 24, 10)
	for _, x := range []struct {
		ime, promjena string
		ispravljen    bool // očitanje ima i ispravljeni vodostaj
		uPopisu       bool
	}{
		{"napomena", `note = 'provjereno'`, false, true},
		{"napomena uz ispravljeno", `note = 'provjereno'`, true, true},
		{"samo protok", `flow_m3s = 950`, false, true},
		{"vodostaj", `level_cm = 302`, false, false},
		{"ispravljeni vodostaj", `level_cm = 302`, true, false},
	} {
		u, koren := cvor(t)
		sud := &sudZadani{sat: kad}
		u.Skokovi = sud.sud
		for h := 1; h < 24; h++ {
			cm, sirovo := 300, (*int)(nil)
			if h == 10 {
				cm = 480
				if x.ispravljen {
					uredjaj := 490
					sirovo = &uredjaj
				}
			}
			upisi(t, u, "proba", javnivodostaji.Podrijetlo, zg(2026, 11, 24, h), cm, sirovo, broj(900), "")
		}
		izmijeni(t, u, `UPDATE readings SET created_at = ?, updated_at = ?`, zg(2026, 11, 24, 23).UTC(), zg(2026, 11, 24, 23).UTC())
		ulozi(t, u, 25)
		ulozi(t, u, 25+40)
		sud.sat = time.Time{} // danas bi prognoza uzela svaku vrijednost
		izmijeni(t, u, `UPDATE readings SET `+x.promjena+`, updated_at = ? WHERE measured_at = ?`, zg(2026, 11, 25+40, 9).UTC(), kad.UTC())
		for noc := range 2 {
			ulozi(t, u, 25+41+noc)
			if v, q := uPopisu(t, koren, "hv-uzivo", "vodostaj", kad, 480), uPopisu(t, koren, "hv-uzivo", "protok", kad, 900); v != x.uPopisu || q != x.uPopisu {
				t.Errorf("%s, %d. noć: vodostaj u popisu %v, protok %v; želim %v", x.ime, noc+1, v, q, x.uPopisu)
			}
		}
	}
}

// skokUSluzbenom je letva sa živim očitanjima iz mađarskog izvora od 18. do
// 22. 11. (300 cm, 900 m³/s), a 20. 11. u 5 i 6 h je krivih −200 i 1300 cm.
// Zadnji put je uložena 40 dana poslije, pa su retci skokova stari.
func skokUSluzbenom(t *testing.T) (*Ulagac, string, *repository.ReadingRepository) {
	t.Helper()
	u, koren := cvor(t)
	skokoviSita(u)
	repo := repository.NewReadingRepository(u.Baza, ledger.New(u.Baza, "proba"))
	krivi := map[time.Time]int{zg(2026, 11, 20, 5): -200, zg(2026, 11, 20, 6): 1300}
	var sva []models.Reading
	for h := zg(2026, 11, 18, 0); h.Before(zg(2026, 11, 23, 0)); h = h.Add(time.Hour) {
		cm, kriv := krivi[h]
		if !kriv {
			cm = 300
		}
		sva = append(sva, uSluzbenom(h, cm))
	}
	preuzmi(t, repo, sva...)
	ulozi(t, u, 23)
	ulozi(t, u, 23+40)
	return u, koren, repo
}

// satUArhivi su vodostaj i protok sata u spojenom nizu; 0 kad ga nema.
func satUArhivi(t *testing.T, koren string, kad time.Time) [2]float64 {
	t.Helper()
	put := filepath.Join(t.TempDir(), "vodostaji.db")
	if _, err := arhiva.Izgradi(koren, put, "proba", nil); err != nil {
		t.Fatal(err)
	}
	a, err := sql.Open("sqlite", db.SamoZaCitanje(put))
	if err != nil {
		t.Fatal(err)
	}
	defer a.Close()
	var out [2]float64
	for i, velicina := range []string{"vodostaj", "protok"} {
		err := a.QueryRow(`SELECT vrijednost FROM spoj WHERE letva = 'proba' AND korak = 'satni' AND velicina = ? AND vrijeme = ?`, velicina, kad.Unix()).Scan(&out[i])
		if err != nil && !errors.Is(err, sql.ErrNoRows) {
			t.Fatal(err)
		}
	}
	return out
}

// Kad služba za sat starog skoka da svoju vrijednost, ona ulazi u arhivu, i
// kad je krivo očitanje u međuvremenu obrisano. Ostaje i kad se poslije
// ispravi živo očitanje. Protok koji služba nije dala ostaje vani dok se
// vodostaj ne ispravi. Službenih 305 cm je između krivih vrijednosti dvaju
// susjednih sati, pa ih zajednički redak ne smije izdvojiti.
func TestUvezenoUzStariSkok(t *testing.T) {
	kad := zg(2026, 11, 20, 5)
	for _, x := range []struct {
		ime     string
		obrisi  bool
		ispravi int // novi vodostaj živog očitanja poslije uvoza
		uvezeno []string
		zelim   [2]float64
	}{
		{"uvezen vodostaj", false, 0, []string{"vodostaj"}, [2]float64{305, 0}},
		{"uvezeno oboje", false, 0, []string{"vodostaj", "protok"}, [2]float64{305, 1200}},
		{"obrisano pa uvezeno", true, 0, []string{"vodostaj", "protok"}, [2]float64{305, 1200}},
		{"uvezeno pa ispravljeno", false, 301, []string{"vodostaj"}, [2]float64{305, 900}},
		{"uvezeno pa ispravljeno na isto", false, 305, []string{"vodostaj"}, [2]float64{305, 900}},
	} {
		u, koren, repo := skokUSluzbenom(t)
		if v := satUArhivi(t, koren, kad); v != [2]float64{} || !uPopisu(t, koren, "vituki", "vodostaj", kad, -200) ||
			!uPopisu(t, koren, "vituki", "vodostaj", kad.Add(time.Hour), 1300) {
			t.Fatalf("%s: skok je u arhivi: %v, popis %+v", x.ime, v, popisPrograma(t, koren))
		}
		if x.obrisi {
			if err := repo.Delete(context.Background(), uSluzbenom(kad, -200).ID); err != nil {
				t.Fatal(err)
			}
			ulozi(t, u, 23+41)
		}
		uvezi(t, koren, 20, 21, x.uvezeno...)
		if x.ispravi > 0 {
			ulozi(t, u, 23+42)
			izmijeni(t, u, `UPDATE readings SET level_cm = ?, updated_at = ? WHERE measured_at = ?`, x.ispravi, zg(2026, 11, 23+42, 9).UTC(), kad.UTC())
		}
		for noc := range 2 {
			ulozi(t, u, 23+43+noc)
			if v := satUArhivi(t, koren, kad); v != x.zelim {
				t.Errorf("%s, %d. noć: vodostaj i protok %v, želim %v; popis %+v", x.ime, noc+1, v, x.zelim, popisPrograma(t, koren))
			}
		}
	}
}

// Promijenjena vrijednost starog skoka i dalje je izdvojena, i kad je iz
// izvora čiji niz drži i službene vrijednosti: drugi protok uz isti vodostaj i
// drugi krivi vodostaj. Stablo piše najviše šest decimala, pa tako i popis.
// Iduće noći popis se više ne mijenja.
func TestPromijenjenStariSkokOstajeIzdvojen(t *testing.T) {
	kad := zg(2026, 11, 20, 5)
	for _, promjena := range []string{`flow_m3s = 950.12345678`, `flow_m3s = 950.12345678, level_cm = 1290`} {
		u, koren, _ := skokUSluzbenom(t)
		izmijeni(t, u, `UPDATE readings SET `+promjena+`, updated_at = ? WHERE measured_at = ?`, zg(2026, 11, 23+40, 9).UTC(), kad.UTC())
		ulozi(t, u, 23+41)
		prije := popisPrograma(t, koren)
		ulozi(t, u, 23+42)
		if v := satUArhivi(t, koren, kad); v != [2]float64{} || !uPopisu(t, koren, "vituki", "protok", kad, 950.123457) {
			t.Errorf("%s: skok je u arhivi: %v, popis %+v", promjena, v, popisPrograma(t, koren))
		}
		if poslije := popisPrograma(t, koren); !slices.EqualFunc(prije, poslije, arhiva.KvarPrograma.IstiUPopisu) {
			t.Errorf("%s: popis se promijenio bez promjene: %+v\nprije %+v", promjena, poslije, prije)
		}
	}
}

// Dobar sat stariji od razdoblja koje se svake noći računa iznova izvor
// poslije promijeni na krivi: sat izlazi iz arhive zajedno s protokom. Iduće
// noći popis je isti, a kad vrijednost opet bude dobra, sat se vrati.
func TestDobarStariSatPostaneKriv(t *testing.T) {
	kad := zg(2026, 11, 20, 5)
	for _, izvor := range []string{javnivodostaji.PodrijetloVizugy, javnivodostaji.Podrijetlo} {
		u, koren := cvor(t)
		skokoviSita(u)
		var sva []models.Reading
		for h := zg(2026, 11, 18, 0); h.Before(zg(2026, 11, 23, 0)); h = h.Add(time.Hour) {
			rd := uSluzbenom(h, 300)
			rd.Origin = izvor
			sva = append(sva, rd)
		}
		repo := repository.NewReadingRepository(u.Baza, ledger.New(u.Baza, "proba"))
		preuzmi(t, repo, sva...)
		ulozi(t, u, 23)
		ulozi(t, u, 23+40)
		var prije []arhiva.KvarPrograma
		for noc, x := range []struct {
			cm       int
			spoj     [2]float64
			izdvojen bool
		}{{300, [2]float64{300, 900}, false}, {1300, [2]float64{}, true}, {1300, [2]float64{}, true}, {301, [2]float64{301, 900}, false}} {
			rd := sva[slices.IndexFunc(sva, func(rd models.Reading) bool { return rd.MeasuredAt.Equal(kad) })]
			rd.LevelCm = &x.cm
			if err := repo.Update(context.Background(), &rd); err != nil {
				t.Fatal(err)
			}
			izmijeni(t, u, `UPDATE readings SET updated_at = ? WHERE measured_at = ?`, zg(2026, 11, 23+40+noc, 9).UTC(), kad.UTC())
			ulozi(t, u, 23+41+noc)
			popis := popisPrograma(t, koren)
			if v := satUArhivi(t, koren, kad); v != x.spoj || len(popis) > 0 != x.izdvojen {
				t.Errorf("%s, %d. noć, %d cm: vodostaj i protok %v, želim %v; popis %+v", izvor, noc+1, x.cm, v, x.spoj, popis)
			}
			if noc == 2 && !slices.EqualFunc(prije, popis, arhiva.KvarPrograma.IstiUPopisu) {
				t.Errorf("%s: popis se promijenio bez promjene: %+v\nprije %+v", izvor, popis, prije)
			}
			prije = popis
		}
	}
}

// O starom satu sudi se ponovno samo kad mu se promijeni vodostaj. Napomena
// uz dobar sat ne izdvaja ga ni kad ga prognoza danas ne bi uzela, jer
// očitanja oko njega možda više nema. Kad se u istom satu promijeni samo
// jedan izvor, izdvoji se samo on.
func TestStariSatSudiSePoPromjeni(t *testing.T) {
	kad := zg(2026, 11, 20, 5)
	u, koren := cvor(t)
	sud := &sudZadani{}
	u.Skokovi = sud.sud
	izvori := map[string]string{javnivodostaji.Podrijetlo: "hv-uzivo", javnivodostaji.PodrijetloHidroView: "geolux-uzivo"}
	for podrijetlo := range izvori {
		for h := 1; h < 24; h++ {
			upisi(t, u, "proba", podrijetlo, zg(2026, 11, 20, h), 300, nil, nil, "")
		}
	}
	izmijeni(t, u, `UPDATE readings SET created_at = measured_at, updated_at = measured_at`)
	ulozi(t, u, 21)
	ulozi(t, u, 21+40)
	sud.sat = kad // danas prognoza ne bi uzela nijednu vrijednost tog sata
	noc := 21 + 41
	provjeri := func(sto string, zelim ...string) {
		t.Helper()
		ulozi(t, u, noc)
		noc++
		var ima []string
		for _, k := range popisPrograma(t, koren) {
			ima = append(ima, k.Izvor+" "+k.Velicina+" "+k.Od.In(models.Zagreb).Format("15:04"))
		}
		if !slices.Equal(ima, zelim) {
			t.Errorf("%s: popis %v, želim %v", sto, ima, zelim)
		}
	}
	izmijeni(t, u, `UPDATE readings SET note = 'provjereno', updated_at = ?`, zg(2026, 11, noc-1, 9).UTC())
	provjeri("napomena")
	izmijeni(t, u, `UPDATE readings SET note = 'opet', level_cm = CASE origin WHEN ? THEN 310 ELSE level_cm END, updated_at = ?`,
		javnivodostaji.Podrijetlo, zg(2026, 11, noc-1, 9).UTC())
	provjeri("promijenjen jedan izvor", "hv-uzivo vodostaj 04:30")
	sud.sat = kad.Add(3 * time.Hour)
	izmijeni(t, u, `UPDATE readings SET level_cm = 305, updated_at = ? WHERE measured_at = ?`, zg(2026, 11, noc-1, 9).UTC(), kad.UTC())
	provjeri("ispravljen sat, a tri sata poslije nepromijenjen")
}

// Protok koji izvor javi tek naknadno, uz vodostaj koji je već izdvojen kao
// skok, ne ulazi u arhivu ni u jednom nizu.
func TestNaknadniProtokUzStariSkok(t *testing.T) {
	kad := zg(2026, 11, 20, 5)
	for podrijetlo, izvor := range map[string]string{javnivodostaji.PodrijetloVizugy: "vituki", javnivodostaji.Podrijetlo: "hv-uzivo"} {
		u, koren := cvor(t)
		skokoviSita(u)
		for h := 1; h < 24; h++ {
			cm := 300
			if h == 5 {
				cm = 1300
			}
			upisi(t, u, "proba", podrijetlo, zg(2026, 11, 20, h), cm, nil, nil, "")
		}
		izmijeni(t, u, `UPDATE readings SET created_at = measured_at, updated_at = measured_at`)
		ulozi(t, u, 21)
		ulozi(t, u, 21+40)
		izmijeni(t, u, `UPDATE readings SET flow_m3s = 1900, updated_at = ? WHERE measured_at = ?`, zg(2026, 11, 21+40, 9).UTC(), kad.UTC())
		for noc := range 2 {
			ulozi(t, u, 21+41+noc)
			popis := popisPrograma(t, koren)
			if v := satUArhivi(t, koren, kad); v != [2]float64{} || len(popis) != 2 || !uPopisu(t, koren, izvor, "protok", kad, 1900) {
				t.Errorf("%s, %d. noć: vodostaj i protok %v, popis %+v", izvor, noc+1, v, popis)
			}
		}
	}
}

// Ispravljen vodostaj starog skoka vrati se u arhivu i kad je jednak protoku
// koji je uz skok izdvojen: redak protoka ne govori o vodostaju.
func TestIspravljenNaBrojProtoka(t *testing.T) {
	kad := zg(2026, 11, 20, 5)
	u, koren := cvor(t)
	skokoviSita(u)
	for h := 1; h < 24; h++ {
		cm := 300
		if h == 5 {
			cm = 1300
		}
		upisi(t, u, "proba", javnivodostaji.PodrijetloVizugy, zg(2026, 11, 20, h), cm, nil, broj(302), "")
	}
	izmijeni(t, u, `UPDATE readings SET created_at = measured_at, updated_at = measured_at`)
	ulozi(t, u, 21)
	ulozi(t, u, 21+40)
	if v := satUArhivi(t, koren, kad); v != [2]float64{} {
		t.Fatalf("skok je u arhivi: %v", v)
	}
	izmijeni(t, u, `UPDATE readings SET level_cm = 302, updated_at = ? WHERE measured_at = ?`, zg(2026, 11, 21+40, 9).UTC(), kad.UTC())
	ulozi(t, u, 21+41)
	if v := satUArhivi(t, koren, kad); v != [2]float64{302, 302} {
		t.Errorf("ispravljen sat: vodostaj i protok %v, popis %+v", v, popisPrograma(t, koren))
	}
}

// Retci susjednih sati spoje se u jedan i kad nisu zadani po vremenu, a isti
// redak zadan dvaput ostane jedan. Inače bi se popis mijenjao iz noći u noć.
func TestSloziSkokove(t *testing.T) {
	redak := func(h int) arhiva.KvarPrograma {
		return redakSata(ocitanje{letva: "proba", izvor: "hv-uzivo", kad: zg(2026, 11, 20, h)}, "vodostaj", 480)
	}
	out := sloziSkokove([]arhiva.KvarPrograma{redak(5), redak(7), redak(6), redak(7), redak(12)})
	var ima []string
	for _, k := range out {
		ima = append(ima, k.Od.In(models.Zagreb).Format("15:04")+"–"+k.Do.In(models.Zagreb).Format("15:04"))
	}
	if !slices.Equal(ima, []string{"04:30–07:29", "11:30–12:29"}) {
		t.Errorf("složeni retci: %v", ima)
	}
}

// Kad se stablo oko starog sata ne da pročitati ili se skokovi za njegovu
// promijenjenu vrijednost ne daju izračunati, retci letve ostaju, a greška
// se javi. Isto je kad stari redak taj sat pokriva i kad ga ne pokriva.
func TestStariSkokOstajeUzGresku(t *testing.T) {
	for _, sat := range []int{10, 5} {
		u, _ := cvor(t)
		upisi(t, u, "proba", javnivodostaji.Podrijetlo, zg(2026, 11, 24, 10), 300, nil, nil, "")
		do := zg(2026, 11, 24, sat).Add(pola - time.Minute)
		stari := []arhiva.KvarPrograma{{Letva: "proba", Izvor: "hv-uzivo", Velicina: "vodostaj", Od: zg(2026, 11, 24, sat).Add(-pola), Do: &do,
			Napomena: napomenaSkoka, Razlog: arhiva.RazlogSkok}}
		ostaju := func(kada string, greska bool) {
			t.Helper()
			out, err := skokoviPopisa(t, u, zg(2027, 1, 5, 1), stari)
			if (err != nil) != greska || !slices.EqualFunc(out, stari, arhiva.KvarPrograma.IstiUPopisu) {
				t.Errorf("redak u %d h, %s: %+v (%v)", sat, kada, out, err)
			}
		}
		poziva := 0
		u.Skokovi = func(string, time.Time, time.Time) (SudSkoka, error) {
			if poziva++; poziva > 1 {
				return nil, errors.New("arhiva zauzeta")
			}
			return &sudZadani{}, nil
		}
		ostaju("skokovi promijenjenog sata", true)
		poziva = 0
		u.Skokovi = func(string, time.Time, time.Time) (SudSkoka, error) { poziva++; return &sudZadani{}, nil }
		if sat == 5 {
			ostaju("promijenjen je drugi sat", false)
		} else if out, err := skokoviPopisa(t, u, zg(2027, 1, 5, 1), stari); err != nil || len(out) > 0 {
			t.Fatalf("ispravljen sat: %+v (%v)", out, err)
		}
		if poziva != 2 { // zadnjih DanaKvarova dana i promijenjeni sat
			t.Errorf("redak u %d h: o promijenjenom satu suđeno je %d puta, želim jednom", sat, poziva-1)
		}
		if err := os.WriteFile(filepath.Join(u.Koren, "dunav", "proba", "proba_hv-uzivo_vodostaj_satni_2026.csv"), []byte("vrijeme_utc;vodostaj_cm\nnije vrijeme;1\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		ostaju("nečitljivo stablo", true)
	}
}

// Kad se očitanja letve ne daju pročitati, skokovi se ne računaju i greška
// se javi. Nečitljiv popis kvarova nije greška letve: on se te noći ne piše
// iznova (popisiKvarove), pa se skokovi ni ne računaju.
func TestSkokoviUzNecitljiveUlaze(t *testing.T) {
	u, koren := cvor(t)
	u.Skokovi = (&sudZadani{}).sud
	popis := filepath.Join(koren, "kvarovi-programa.csv")
	if err := os.Mkdir(popis, 0o755); err != nil {
		t.Fatal(err)
	}
	var iz Ishod
	if err := u.izracunajSkokove("proba", nil, zg(2026, 11, 25, 1), &iz); err != nil || iz.skokovi != nil {
		t.Errorf("nečitljiv popis: %v, skokovi %v", err, iz.skokovi)
	}
	if err := os.Remove(popis); err != nil {
		t.Fatal(err)
	}
	if err := u.Baza.Close(); err != nil {
		t.Fatal(err)
	}
	if err := u.izracunajSkokove("proba", nil, zg(2026, 11, 25, 1), &iz); err == nil || iz.skokovi != nil {
		t.Errorf("zatvorena baza: %v, skokovi %v", err, iz.skokovi)
	}
}
