package web

import (
	"context"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"gocop/internal/models"
)

// U noći prijelaza na zimsko vrijeme 2026. sat 02:00 postoji dvaput: prvi put
// u 00:00 UTC (ljetno vrijeme), drugi put u 01:00 UTC (zimsko).
var (
	prviDva  = time.Date(2026, 10, 25, 0, 0, 0, 0, time.UTC)
	drugiDva = time.Date(2026, 10, 25, 1, 0, 0, 0, time.UTC)
)

// kvarIzPolja šalje obrazac „Označi kvar uređaja” s poljima od i do.
func kvarIzPolja(h *ReadingsHandler, st *models.Station, od, do string, sada time.Time) (models.KvarUredjaja, string) {
	forma := url.Values{"od": {od}}
	if do != "" {
		forma.Set("do", do)
	}
	r := httptest.NewRequest(http.MethodPost, "/", strings.NewReader(forma.Encode()))
	r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	return h.oznakaIzObrasca(r, st, sada)
}

// Za svaki puni sat od 1. 3. do 1. 12., i za sat kojeg u noći prijelaza na
// ljetno vrijeme nema, obrazac kvara uzima isto vrijeme kao prije; jedini
// izuzetak je 02:00 u noći prijelaza na zimsko vrijeme.
func TestOznakaKvaraIstaIzvanPrijelaza(t *testing.T) {
	h, st := &ReadingsHandler{}, &models.Station{Code: "letva-proba"}
	sada := time.Date(2026, 12, 10, 12, 0, 0, 0, time.UTC)
	staro := func(polje string) time.Time {
		v, err := time.ParseInLocation(oblikSata, polje, models.Zagreb)
		if err != nil {
			t.Fatal(err)
		}
		return v.Truncate(time.Hour)
	}
	provjereno := 0
	for dan := time.Date(2026, 3, 1, 0, 0, 0, 0, time.UTC); !dan.After(time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)); dan = dan.AddDate(0, 0, 1) {
		for sat := range 24 {
			polje := dan.Add(time.Duration(sat) * time.Hour).Format(oblikSata)
			if polje == "2026-10-25T02:00" || (dan.Month() == 12 && sat > 0) {
				continue
			}
			zeli := staro(polje)
			if k, poruka := kvarIzPolja(h, st, polje, polje, sada); poruka != "" || !k.Od.Equal(zeli) || k.Do == nil || !k.Do.Equal(zeli) {
				t.Errorf("%s: početak %s, kraj %v, %q; želim %s", polje, k.Od, k.Do, poruka, zeli)
			}
			if k, poruka := kvarIzPolja(h, st, polje, "", sada); poruka != "" || !k.Od.Equal(zeli) || k.Do != nil {
				t.Errorf("%s bez kraja: %s %v %q", polje, k.Od, k.Do, poruka)
			}
			provjereno++
		}
	}
	// 275 dana po 24 sata, bez 02:00 u noći prijelaza, s ponoći 1. 12.
	if provjereno != 275*24 {
		t.Errorf("provjereno %d sati", provjereno)
	}
}

// Prijedlog početka u noći prijelaza na zimsko vrijeme program prima, gdje
// god završila zatvorena oznaka i gdje god bilo zadnje očitanje (svakih
// deset minuta od 23 h UTC do 3 h UTC).
func TestPrijedlogPocetkaUNociPrijelaza(t *testing.T) {
	sada := time.Date(2026, 10, 25, 6, 0, 0, 0, time.UTC)
	od, do := time.Date(2026, 10, 24, 23, 0, 0, 0, time.UTC), time.Date(2026, 10, 25, 3, 0, 0, 0, time.UTC)
	for kraj := od; !kraj.After(do); kraj = kraj.Add(10 * time.Minute) {
		oznake := []models.KvarUredjaja{{Od: kraj.Add(-6 * time.Hour), Do: &kraj}}
		for zadnje := od; !zadnje.After(do); zadnje = zadnje.Add(10 * time.Minute) {
			polje := prijedlogPocetka(nil, &models.Reading{MeasuredAt: zadnje}, sada, kraj)
			upisano, err := time.ParseInLocation(oblikSata, polje, models.Zagreb)
			if err != nil {
				t.Fatal(err)
			}
			oba := ranijiIKasniji(upisano)
			k := models.KvarUredjaja{Od: oba[0].Truncate(time.Hour)}
			if poruka := pocetakBezPreklapanja(&k, oba[1], oznake, sada); poruka != "" {
				t.Errorf("oznaka do %s, zadnje %s: prijedlog %s odbijen: %q", kraj, zadnje, polje, poruka)
			}
		}
	}
}

// U noći prijelaza na zimsko vrijeme početak je raniji, a kraj kasniji od
// dva sata 02:00, osim kad raniji početak pada u postojeću oznaku, a kasniji ne.
func TestOznakaKvaraNocPrijelazaNaZimsko(t *testing.T) {
	sada := time.Date(2026, 10, 25, 9, 0, 0, 0, time.UTC)
	h, st := &ReadingsHandler{}, &models.Station{Code: "letva-proba"}
	if k, poruka := kvarIzPolja(h, st, "2026-10-25T02:00", "", sada); poruka != "" || !k.Od.Equal(prviDva) {
		t.Errorf("otvorena od 02:00: %s %q", k.Od, poruka)
	}
	if k, poruka := kvarIzPolja(h, st, "2026-10-25T02:30", "2026-10-25T02:30", sada); poruka != "" || !k.Od.Equal(prviDva) || k.Do == nil || !k.Do.Equal(drugiDva) {
		t.Errorf("od 02:30 do 02:30: %s %v %q", k.Od, k.Do, poruka)
	}
	if do, poruka := krajIzObrasca("2026-10-25T02:00", prviDva, sada); poruka != "" || do == nil || !do.Equal(drugiDva) {
		t.Errorf("kraj 02:00: %v %q", do, poruka)
	}
	// isti par iz bilo kojeg od dva trenutka, i kad čitanje vrati raniji
	for _, t0 := range []time.Time{prviDva, drugiDva, prviDva.Add(30 * time.Minute)} {
		if oba := ranijiIKasniji(t0); !oba[0].Equal(prviDva.Add(t0.Sub(t0.Truncate(time.Hour)))) || !oba[1].Equal(drugiDva.Add(t0.Sub(t0.Truncate(time.Hour)))) {
			t.Errorf("par za %s: %v", t0, oba)
		}
	}

	p, letva, repo := postavaOznake(t, &kvaroviSPamcenjem{})
	ctx := context.Background()
	zatvorena := func(kraj time.Time) models.KvarUredjaja {
		t.Helper()
		o := models.KvarUredjaja{Letva: letva.Code, Od: time.Date(2026, 10, 24, 18, 0, 0, 0, time.UTC)}
		if err := repo.Oznaci(ctx, &o, sada); err != nil {
			t.Fatal(err)
		}
		if _, err := repo.Zatvori(ctx, o.ID, "Ivo Ivić", "iivic", kraj); err != nil {
			t.Fatal(err)
		}
		return o
	}
	// stara oznaka završila je u prvom satu 02:00: raniji početak pada u nju
	stara := zatvorena(prviDva.Add(30 * time.Minute))
	for _, do := range []string{"", "2026-10-25T04:00"} {
		if k, poruka := kvarIzPolja(p.h, letva, "2026-10-25T02:00", do, sada); poruka != "" || !k.Od.Equal(drugiDva) {
			t.Errorf("iza oznake do prvog 02:30, kraj %q: %s %q", do, k.Od, poruka)
		}
	}
	if _, err := repo.ObrisiSamo(ctx, stara.ID); err != nil {
		t.Fatal(err)
	}
	// stara oznaka završila je u drugom satu 02:00: ni kasniji ne prolazi
	zatvorena(drugiDva.Add(30 * time.Minute))
	if _, poruka := kvarIzPolja(p.h, letva, "2026-10-25T02:00", "", sada); poruka != "Kvar nije označen: uređaj je već bio označen kao pokvaren do 25. 10. u 2 h. Upiši početak poslije toga." {
		t.Errorf("iza oznake do drugog 02:30: %q", poruka)
	}
}

// Dok traje prvi od dva sata 02:00, drugi je još u budućnosti: kraj je tada
// prvi, a ne poruka da je „Do kada” u budućnosti.
func TestKrajKvaraUPrvomSatuPrijelaza(t *testing.T) {
	for _, s := range []struct{ sada, zeli time.Time }{
		{prviDva.Add(30 * time.Minute), prviDva},
		{drugiDva.Add(-time.Second), prviDva},
		{drugiDva, drugiDva},
	} {
		do, poruka := krajIzObrasca("2026-10-25T02:00", prviDva.Add(-time.Hour), s.sada)
		if poruka != "" || do == nil || !do.Equal(s.zeli) {
			t.Errorf("u %s: kraj %v, %q; želim %s", s.sada, do, poruka, s.zeli)
		}
	}
	if do, poruka := krajIzObrasca("2026-10-25T02:00", prviDva.Add(-time.Hour), prviDva.Add(-time.Minute)); do != nil || !strings.Contains(poruka, "u budućnosti") {
		t.Errorf("prije oba sata: %v, %q", do, poruka)
	}
}
