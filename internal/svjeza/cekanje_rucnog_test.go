package svjeza

import (
	"database/sql"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"gocop/internal/arhiva"
	"gocop/internal/db"
	"gocop/internal/javnivodostaji"
	"gocop/internal/models"
)

// Brojevi u ovim provjerama su izmišljeni.

// letvaSIspadom: letva „ceka” 24. 11. javlja svaki sat uz ispravak −30 (uređaj
// 300, ispravljeno 270), od 6 do 13 h ne javlja ništa, a od 14 h opet javlja
// sa starim ispravkom.
func letvaSIspadom(t *testing.T) (*Ulagac, string) {
	t.Helper()
	u, koren := cvor(t)
	if _, err := u.Baza.Exec(`INSERT INTO stations (id, code, name, created_at, updated_at)
		VALUES ('st-ceka', 'ceka', 'Letva ceka', datetime('now'), datetime('now'))`); err != nil {
		t.Fatal(err)
	}
	sirovo := 300
	for h := range 24 {
		if h < 6 || h > 13 {
			upisi(t, u, "ceka", javnivodostaji.Podrijetlo, zg(2026, 11, 24, h), 270, &sirovo, nil, "")
		}
	}
	return u, koren
}

// vrijednostiArhive gradi arhivu letve iz stabla i vraća satne vodostaje
// spojenog niza i svakog izvora, po izvoru, redom.
func vrijednostiArhive(t *testing.T, koren, letva string) map[string][]string {
	t.Helper()
	put := filepath.Join(t.TempDir(), "vodostaji.db")
	if _, err := arhiva.Izgradi(koren, put, letva, nil); err != nil {
		t.Fatal(err)
	}
	a, err := sql.Open("sqlite", db.SamoZaCitanje(put))
	if err != nil {
		t.Fatal(err)
	}
	defer a.Close()
	spoj, err := stupac(a, `SELECT strftime('%H', vrijeme, 'unixepoch') || '=' || CAST(vrijednost AS INTEGER)
		FROM spoj WHERE letva = ? AND velicina = 'vodostaj' AND korak = 'satni' ORDER BY vrijeme`, letva)
	if err != nil {
		t.Fatal(err)
	}
	out := map[string][]string{"spoj": spoj}
	for _, izvor := range []string{"hv-uzivo", "hv-uzivo-kvar", "hv-uzivo-ispravljeno", "hv-uzivo-ispravljeno-kvar", "geolux-uzivo", "geolux-uzivo-kvar"} {
		v, err := stupac(a, `SELECT strftime('%H', o.vrijeme, 'unixepoch') || '=' || CAST(o.vrijednost AS INTEGER)
			FROM ocitanja o JOIN nizovi n ON n.id = o.niz
			WHERE n.letva = ? AND n.izvor = ? AND n.velicina = 'vodostaj' AND n.vrsta = 'satni' ORDER BY o.vrijeme`, letva, izvor)
		if err != nil {
			t.Fatal(err)
		}
		out[izvor] = v
	}
	return out
}

// zapisiSati su zapisi „sat=vrijednost” za sate od do do (UTC) s istom
// vrijednošću.
func zapisiSati(od, do, v int) []string {
	var out []string
	for h := od; h <= do; h++ {
		out = append(out, fmt.Sprintf("%02d=%d", h, v))
	}
	return out
}

// Dok vrijednosti uređaja čekaju ručno očitanje, svježa arhiva za njih
// upiše redak u popis kvarova programa, samo za živi niz, od prvog
// očitanja koje čeka i bez kraja, s razlogom po stanju čekanja. Ti sati
// nisu ni u živom nizu ni u spoju. Ispravljeni vodostaj retka nema, jer bi
// zaustavio objavu paketa. Kad ručno stigne, redak nestane, a gradnja
// vrati sate: ispravljeni vodostaj s novim ispravkom, a kad se ručno slaže
// s uređajem, samo vrijednost uređaja.
func TestPopisKvarovaCekanjeRucnog(t *testing.T) {
	u, koren := letvaSIspadom(t)
	cekanja := map[string]models.CekanjeRucnog{
		"ceka":             {Od: zg(2026, 11, 24, 14).Add(20 * time.Second), Stanje: models.NakonIspada},
		"nema-je-u-stablu": {Od: zg(2026, 11, 24, 9), Stanje: models.CekaDrugoRucno},
	}
	u.CekanjaRucnog = func(time.Time) (map[string]models.CekanjeRucnog, error) { return cekanja, nil }
	iz, err := u.Ulozi(zg(2026, 11, 25, 1), true, false)
	if err != nil || !slices.Contains(iz.Letve, "ceka") {
		t.Fatalf("ulaganje: %+v %v", iz, err)
	}
	popis := popisPrograma(t, koren)
	if len(popis) != 1 {
		t.Fatalf("retci čekanja %+v, želim jedan", popis)
	}
	if k := popis[0]; k.Letva != "ceka" || k.Izvor != "hv-uzivo" || k.Velicina != "vodostaj" || !k.Od.Equal(zg(2026, 11, 24, 14)) ||
		k.Do != nil || k.Razlog != "nakon-ispada" || k.Napomena != "mjerni uređaj poslije ispada čeka ručno očitanje" {
		t.Errorf("redak čekanja %+v", k)
	}
	// UTC: 24. 11. u 0 h po našem je 23 h prethodnog dana, pa su sati
	// prije ispada 23 i 0–4, a poslije ispada 13–22
	prije := append([]string{"23=300"}, zapisiSati(0, 4, 300)...)
	ispravljeno := append([]string{"23=270"}, zapisiSati(0, 4, 270)...)
	v := vrijednostiArhive(t, koren, "ceka")
	if !slices.Equal(v["spoj"], ispravljeno) || !slices.Equal(v["hv-uzivo"], prije) || !slices.Equal(v["hv-uzivo-kvar"], zapisiSati(13, 22, 300)) ||
		len(v["hv-uzivo-ispravljeno-kvar"]) != 0 {
		t.Errorf("dok čeka: %v", v)
	}

	// ručno očitanje postavi novi ispravak −40 i ispravi sate od kraja ispada
	if _, err := u.Baza.Exec(`UPDATE readings SET level_cm = 260 WHERE station_id = 'st-ceka' AND measured_at >= ?`,
		zg(2026, 11, 24, 14).UTC()); err != nil {
		t.Fatal(err)
	}
	delete(cekanja, "ceka")
	if iz, err := u.Ulozi(zg(2026, 11, 25, 2), true, false); err != nil || !slices.Equal(iz.Kvarovi, []string{"ceka"}) {
		t.Fatalf("nakon ručnog: %v %v", iz.Kvarovi, err)
	}
	if popis := popisPrograma(t, koren); len(popis) != 0 {
		t.Errorf("nakon ručnog u popisu je %+v", popis)
	}
	poslije := slices.Concat(prije, zapisiSati(13, 22, 300))
	v = vrijednostiArhive(t, koren, "ceka")
	novi := slices.Concat(ispravljeno, zapisiSati(13, 22, 260))
	if !slices.Equal(v["spoj"], novi) || !slices.Equal(v["hv-uzivo"], poslije) || len(v["hv-uzivo-kvar"]) != 0 ||
		!slices.Equal(v["hv-uzivo-ispravljeno"], novi) {
		t.Errorf("nakon ručnog: %v", v)
	}

	// ručno se slaže s uređajem: ispravka od kraja ispada nema
	if _, err := u.Baza.Exec(`UPDATE readings SET level_cm = 300, sirovo_cm = NULL WHERE station_id = 'st-ceka' AND measured_at >= ?`,
		zg(2026, 11, 24, 14).UTC()); err != nil {
		t.Fatal(err)
	}
	if _, err := u.Ulozi(zg(2026, 11, 25, 3), true, false); err != nil {
		t.Fatal(err)
	}
	v = vrijednostiArhive(t, koren, "ceka")
	if !slices.Equal(v["spoj"], slices.Concat(ispravljeno, zapisiSati(13, 22, 300))) || !slices.Equal(v["hv-uzivo-ispravljeno"], ispravljeno) {
		t.Errorf("ručno se slaže s uređajem: %v", v)
	}
}

// Svako stanje čekanja daje redak sa svojim razlogom i napomenom, a
// gradnja ih sve čita kao čekanje ručnog očitanja.
func TestRetciCekanjaPoStanju(t *testing.T) {
	u, _ := letvaSIspadom(t)
	if _, err := u.Ulozi(zg(2026, 11, 25, 1), true, false); err != nil {
		t.Fatal(err)
	}
	for _, s := range []models.StanjeCekanja{models.NakonIspada, models.CekaDrugoRucno, models.RazlikaVecaOd150} {
		u.CekanjaRucnog = func(time.Time) (map[string]models.CekanjeRucnog, error) {
			return map[string]models.CekanjeRucnog{"ceka": {Od: zg(2026, 11, 24, 14), Stanje: s}}, nil
		}
		retci, gr, err := u.retciCekanja(zg(2026, 11, 25, 2), nil)
		if err != nil || gr != nil || len(retci) != 1 || retci[0].Razlog != string(s) || retci[0].Napomena != s.Napomena() || !models.JeCekanje(retci[0].Razlog) {
			t.Errorf("%s: %+v %v", s, retci, err)
		}
	}
}

// Kad se čekanje ne da pročitati ni za jednu letvu, popis se ne piše, a
// ulaganje to javi. Letva kojoj se ne da pročitati čekanje ili stablo
// zadrži svoje stare retke čekanja, a ostale letve idu dalje, kao kod
// oznaka.
func TestPopisKvarovaCekanjeRucnogGreske(t *testing.T) {
	u, koren := letvaSIspadom(t)
	if _, err := u.Baza.Exec(`INSERT INTO stations (id, code, name, created_at, updated_at)
		VALUES ('st-druga', 'druga', 'Letva druga', datetime('now'), datetime('now'))`); err != nil {
		t.Fatal(err)
	}
	sirovo := 300
	for h := range 24 {
		upisi(t, u, "druga", javnivodostaji.Podrijetlo, zg(2026, 11, 24, h), 270, &sirovo, nil, "")
	}
	u.CekanjaRucnog = func(time.Time) (map[string]models.CekanjeRucnog, error) { return nil, errors.New("baza zaključana") }
	if _, err := u.Ulozi(zg(2026, 11, 25, 1), true, false); err == nil || !strings.Contains(err.Error(), "baza zaključana") {
		t.Errorf("greška čekanja: %v", err)
	}
	if popis := popisPrograma(t, koren); len(popis) != 0 {
		t.Errorf("popis uz grešku čekanja: %+v", popis)
	}

	ceka := models.CekanjeRucnog{Od: zg(2026, 11, 24, 14), Stanje: models.NakonIspada}
	u.CekanjaRucnog = func(time.Time) (map[string]models.CekanjeRucnog, error) {
		return map[string]models.CekanjeRucnog{"ceka": ceka}, nil
	}
	if _, err := u.Ulozi(zg(2026, 11, 25, 2), true, false); err != nil {
		t.Fatal(err)
	}
	u.CekanjaRucnog = func(time.Time) (map[string]models.CekanjeRucnog, error) {
		return map[string]models.CekanjeRucnog{"druga": ceka}, models.GreskeCekanja{"ceka": errors.New("vodostaj nije cijeli broj")}
	}
	if _, err := u.Ulozi(zg(2026, 11, 25, 3), true, false); err == nil || !strings.Contains(err.Error(), "vodostaj nije cijeli broj") {
		t.Errorf("greška čekanja jedne letve: %v", err)
	}
	popis := popisPrograma(t, koren)
	var letve []string
	for _, k := range popis {
		letve = append(letve, k.Letva)
	}
	if !slices.Equal(letve, []string{"ceka", "druga"}) {
		t.Errorf("uz grešku jedne letve retci čekanja %+v", popis)
	}

	// zadržavaju se samo retci čekanja živih izvora: oznaku piše svoj dio,
	// a dojavu koja nije živa prijenos
	oznaka := arhiva.KvarPrograma{Letva: "ceka", Izvor: "hv-uzivo", Velicina: "vodostaj", Od: zg(2026, 11, 24, 2), Razlog: arhiva.RazlogOznaka}
	nijeZiv := arhiva.KvarPrograma{Letva: "ceka", Izvor: "letva-hv", Velicina: "vodostaj", Od: zg(2026, 11, 24, 14), Razlog: string(models.NakonIspada)}
	bezStabla := &Ulagac{Koren: filepath.Join(t.TempDir(), "nema"), CekanjaRucnog: u.CekanjaRucnog}
	retci, gr, err := bezStabla.retciCekanja(zg(2026, 11, 25, 4), append(popis, oznaka, nijeZiv))
	slices.SortFunc(retci, func(a, b arhiva.KvarPrograma) int { return strings.Compare(a.Letva, b.Letva) })
	if err != nil || gr == nil || !slices.Equal(retci, popis) {
		t.Errorf("nečitljivo stablo letve koja čeka: %+v %v %v", retci, gr, err)
	}
}

// Retke čekanja program piše sam, kao retke oznaka i susjeda: stari redak
// čekanja nije redak bez razloga, a preneseni redak čekanja na dojavi koja
// nije živa ostaje uz grešku prijenosa i kao zadržani redak. Redak s
// razlogom koji program ne zna ostaje kakav jest. Brojevi su izmišljeni.
func TestRetciCekanjaKaoRetciPrograma(t *testing.T) {
	dolje, gore := 299.0, 301.0
	for _, s := range []models.StanjeCekanja{models.NakonIspada, models.CekaDrugoRucno, models.RazlikaVecaOd150} {
		k := arhiva.KvarPrograma{Letva: "proba", Izvor: "letva-hv", Velicina: "vodostaj", Od: zg(2026, 11, 24, 14),
			Najmanje: &dolje, Najvise: &gore, Razlog: string(s)}
		if ostali, err := retciBezRazloga([]arhiva.KvarPrograma{k}); len(ostali) != 0 || err != nil {
			t.Errorf("%s: redak bez razloga %+v (%v)", s, ostali, err)
		}
		if g := stariPreneseni([]arhiva.KvarPrograma{k}, "proba"); len(g) != 1 {
			t.Errorf("%s: stari preneseni %+v", s, g)
		}
		if !prenesenRedak(k, "proba") {
			t.Errorf("%s: nije preneseni redak", s)
		}
	}
	nepoznat := arhiva.KvarPrograma{Letva: "proba", Izvor: "letva-hv", Velicina: "vodostaj", Najmanje: &dolje, Najvise: &gore, Razlog: "nepoznat"}
	if ostali, err := retciBezRazloga([]arhiva.KvarPrograma{nepoznat}); len(ostali) != 1 || err == nil {
		t.Errorf("nepoznat razlog: %+v (%v)", ostali, err)
	}
	if g := stariPreneseni([]arhiva.KvarPrograma{nepoznat}, "proba"); len(g) != 0 || prenesenRedak(nepoznat, "proba") {
		t.Errorf("nepoznat razlog kao preneseni redak: %+v", g)
	}
}

// Redak čekanja živog izvora prenese se na uvezeni niz istog uređaja, za
// sate s istom vrijednošću, s razlogom čekanja: inače bi uvezeni niz te
// sate vratio u spoj.
func TestCekanjePrenesenoNaUvezeniNiz(t *testing.T) {
	u, koren := letvaSIspadom(t)
	if _, err := u.Ulozi(zg(2026, 11, 25, 1), true, false); err != nil {
		t.Fatal(err)
	}
	mape, err := filepath.Glob(filepath.Join(koren, "*", "ceka"))
	if err != nil || len(mape) != 1 {
		t.Fatalf("mapa letve u stablu: %v %v", mape, err)
	}
	uvezeni := "vrijeme;vodostaj_cm\n2026-11-24 15:00:00;300\n2026-11-24 16:00:00;300\n"
	if err := os.WriteFile(filepath.Join(mape[0], "ceka_letva-hv_vodostaj_satni_2026.csv"), []byte(uvezeni), 0o644); err != nil {
		t.Fatal(err)
	}
	u.CekanjaRucnog = func(time.Time) (map[string]models.CekanjeRucnog, error) {
		return map[string]models.CekanjeRucnog{"ceka": {Od: zg(2026, 11, 24, 14), Stanje: models.NakonIspada}}, nil
	}
	if _, err := u.Ulozi(zg(2026, 11, 25, 2), true, false); err != nil {
		t.Fatal(err)
	}
	var prenesen []arhiva.KvarPrograma
	for _, k := range popisPrograma(t, koren) {
		if k.Izvor == "letva-hv" {
			prenesen = append(prenesen, k)
		}
	}
	if len(prenesen) != 1 || prenesen[0].Razlog != string(models.NakonIspada) || !models.JeCekanje(prenesen[0].Razlog) {
		t.Errorf("preneseni redak čekanja %+v", prenesen)
	}
}
