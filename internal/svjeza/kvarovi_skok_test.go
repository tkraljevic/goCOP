package svjeza

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"
	"time"

	"gocop/internal/arhiva"
	"gocop/internal/javnivodostaji"
	"gocop/internal/models"
	"gocop/internal/prognoza"
)

// Svi brojevi u ovim provjerama su izmišljeni.

// skokoviSita daje ulaganju pravilo skoka kakvo ima prognoza, uz letvu koja
// nikad nije bila iznad 700 cm.
func skokoviSita(u *Ulagac) {
	sito := prognoza.NovoSito(u.Baza, nil, nil).SGranicom(func(context.Context, string) (models.GranicaLetve, bool) {
		return models.GranicaLetve{Cm: 700 + models.IznadNajvisegCm}, true
	})
	u.Skokovi = func(letva string, od, do time.Time) ([]KvarLetve, error) {
		sati, err := sito.Skokovi(context.Background(), letva, od, do)
		var out []KvarLetve
		for _, s := range sati {
			out = append(out, KvarLetve{Od: s.Od, Do: s.Do})
		}
		return out, err
	}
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
		out, err := u.retciSkokova(sada, []string{"proba"}, stari)
		if (err != nil) != strings.HasPrefix(kada, "greška") || !slices.EqualFunc(out, want, arhiva.KvarPrograma.IstiUPopisu) {
			t.Errorf("%s: %+v (%v)\nželim %+v", kada, out, err, want)
		}
	}
	provjeri("bez pravila skoka", star, rubni, drugaLetva)
	p := &prepoznavacZadani{greska: errors.New("baza zauzeta")}
	u.Skokovi = p.kvar
	provjeri("greška pravila skoka", star, rubni, drugaLetva)
	p.greska = nil
	provjeri("bez skoka", star, drugaLetva)
	p.kvarovi = map[string][]KvarLetve{"proba": {{Od: zg(2026, 11, 20, 13), Do: zg(2026, 11, 20, 13)}}}
	out, err := u.retciSkokova(sada, []string{"proba"}, stari)
	if err != nil || len(out) != 5 || out[2].Izvor != "geolux-uzivo" || out[3].Velicina != "protok" || out[4].Izvor != "hv-uzivo" ||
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
