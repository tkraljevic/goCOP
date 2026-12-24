package web

import (
	"context"
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"gocop/internal/models"
	"gocop/internal/plato"
	"gocop/internal/pomocnik"
	"gocop/internal/repository"
	"gocop/internal/service"
)

// prikazAlata je prag Primjerske Luke u alatima, kao „prag|status|razlog”:
// zadnje očitanje u get_latest_readings, zadnje očitanje u get_readings i
// vs_thresholds u get_station; od kaže ima li threshold_from.
type prikazAlata struct {
	zadnje, ocitanje, letva string
	odZadnje, odLetve       bool
	napomenaLetve           string // note uz vs_thresholds
}

func pragAlata(prag string, s pomocnik.StadijUzKvarJa) string {
	return prag + "|" + s.ThresholdStatus + "|" + s.ThresholdNote
}

// izvoriAlata su izvori alata s istom provjerom kvara koju imaju zasloni
// (prov); nil: alati bez provjere.
func (p *postavaStadija) izvoriAlata(prov *service.ProvjeraKvara) pomocnik.IzvoriOcitanja {
	iz := pomocnik.IzvoriOcitanja{Letve: p.h.stationService, Ocitanja: p.h.readingService,
		Ustroj: service.NewOrgService(repository.NewOrgRepository(p.baza, p.rec), nil), Moduli: sviModuli{}}
	if prov != nil {
		iz.Stadij = prov
		iz.UzKvar = func(ctx context.Context, l []models.GaugeSummary) []models.GaugeSummary {
			return p.h.readingService.UzKvar(ctx, prov, l, nil)
		}
	}
	return iz
}

// zoviAlat zove alat ime kao uprava i čita njegov JSON u out.
func zoviAlat(t *testing.T, iz pomocnik.IzvoriOcitanja, ime, ulaz string, out any) {
	t.Helper()
	admin := &models.User{ID: uuid.New(), Username: "uprava", IsGlobalAdmin: true, IsActive: true}
	k := pomocnik.Korisnik{User: admin, Perms: &models.UserPermissions{IsGlobalAdmin: true, User: *admin}}
	alati := pomocnik.AlatiOcitanja(iz)
	i := slices.IndexFunc(alati, func(a pomocnik.Alat) bool { return a.Ime == ime })
	if i < 0 {
		t.Fatalf("nema alata %s", ime)
	}
	v, err := alati[i].Izvedi(context.Background(), k, json.RawMessage(ulaz))
	if err != nil {
		t.Fatalf("%s: %v", ime, err)
	}
	b, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(b, out); err != nil {
		t.Fatal(err)
	}
}

// alati zove get_latest_readings, get_readings i get_station s provjerom
// kvara prov (izvoriAlata).
func (p *postavaStadija) alati(t *testing.T, prov *service.ProvjeraKvara) prikazAlata {
	t.Helper()
	iz := p.izvoriAlata(prov)
	var out prikazAlata
	var zadnja pomocnik.OdgovorZadnjih
	zoviAlat(t, iz, "get_latest_readings", `{}`, &zadnja)
	for _, z := range zadnja.Stations {
		if z.Code == p.luka.Code {
			out.zadnje, out.odZadnje = pragAlata(z.Threshold, z.StadijUzKvarJa), z.ThresholdFrom != nil
		}
	}
	var ocitanja pomocnik.OdgovorOcitanja
	zoviAlat(t, iz, "get_readings", `{"station":"`+p.luka.Code+`","hours":24}`, &ocitanja)
	if len(ocitanja.Readings) > 0 {
		o := ocitanja.Readings[0]
		out.ocitanje = pragAlata(o.Threshold, o.StadijUzKvarJa)
	}
	var letva pomocnik.LetvaJa
	zoviAlat(t, iz, "get_station", `{"station":"`+p.luka.Code+`"}`, &letva)
	if v := letva.VsThresholds; v != nil {
		out.letva, out.odLetve, out.napomenaLetve = pragAlata(v.Reached, v.StadijUzKvarJa), v.ThresholdFrom != nil, v.Note
	}
	return out
}

// Odluke (23. 12. 2026.), „Stadij obrane kad je mjerni uređaj u kvaru”:
// alati uz prag vrijednosti uređaja daju threshold_status i threshold_note
// za isti slučaj kao zasloni. Za razliku od zaslona, „nije provjereno”
// stoji i uz izuzetu letvu i na računalu bez provjere.
func TestStadijUzKvarUAlatima(t *testing.T) {
	const (
		redovna     = "prag redovne obrane"
		izvanredna  = "prag izvanredne obrane"
		bezKvara    = izvanredna + "||"
		nepotvrdeno = izvanredna + "|not_confirmed|"
	)
	sviIsti := func(t *testing.T, v prikazAlata, want string) {
		t.Helper()
		if v.zadnje != want || v.ocitanje != want || v.letva != want {
			t.Errorf("get_latest_readings %q, get_readings %q, get_station %q; treba %q", v.zadnje, v.ocitanje, v.letva, want)
		}
	}
	t.Run("A: zadnje dobro, a očitanje u kvaru bez praga", func(t *testing.T) {
		p := novaPostavaStadija(t, &kvaroviZadani{})
		p.oznaci(t)
		v := p.alati(t, p.prov)
		want := redovna + "|from_last_good|" + service.RazlogKvaraOperatera
		if v.zadnje != want || v.letva != want || !v.odZadnje || !v.odLetve {
			t.Errorf("get_latest_readings %q (od %v), get_station %q (od %v)", v.zadnje, v.odZadnje, v.letva, v.odLetve)
		}
		if v.ocitanje != "||"+service.RazlogKvaraOperatera {
			t.Errorf("get_readings: %q", v.ocitanje)
		}
		if !strings.HasPrefix(p.prikaz(t).popis, "Redovna obrana (iz očitanja ") {
			t.Error("popis letava nije u slučaju A")
		}
	})
	t.Run("A bez dobrog očitanja: prag se ne zna", func(t *testing.T) {
		p := novaPostavaStadija(t, &kvaroviZadani{})
		k := &models.KvarUredjaja{Letva: p.luka.Code, Od: p.sat.Add(-6 * time.Hour), Oznacio: "Ana Anić", Razlog: "uređaj stoji"}
		if err := p.oznake.Oznaci(context.Background(), k, p.sad); err != nil {
			t.Fatal(err)
		}
		v := p.alati(t, p.prov)
		want := "|not_known|mjerni uređaj je u kvaru, a dobrog očitanja u zadnjih 14 dana nema"
		if v.zadnje != want || v.odZadnje || v.odLetve || v.letva != want || v.napomenaLetve != "" {
			t.Errorf("get_latest_readings %q (od %v), get_station %q (od %v, napomena %q)", v.zadnje, v.odZadnje, v.letva, v.odLetve, v.napomenaLetve)
		}
	})
	t.Run("B: prepoznat kvar", func(t *testing.T) {
		kv := &kvaroviZadani{}
		p := novaPostavaStadija(t, kv)
		kv.stanje = map[string]*plato.Kvar{p.luka.Code: {Vrsta: plato.Zaglavljen, Od: p.sat.Add(-2 * time.Hour), Do: p.sat, Cm: 412, Traje: true}}
		sviIsti(t, p.alati(t, p.prov), nepotvrdeno+service.RazlogVjerojatnogKvara)
		if p.prikaz(t).popis != "Izvanredna obrana · nije potvrđeno" {
			t.Error("popis letava nije u slučaju B")
		}
	})
	t.Run("B: izuzeta letva čeka ručno očitanje", func(t *testing.T) {
		kv := &kvaroviZadani{izuzete: map[string]bool{}}
		p := novaPostavaStadija(t, kv)
		kv.izuzete[p.luka.Code] = true
		p.cekaRucno(kv)
		sviIsti(t, p.alati(t, p.prov), nepotvrdeno+service.RazlogCekanjaRucnog)
	})
	t.Run("C: provjera ne radi", func(t *testing.T) {
		kv := &kvaroviZadani{greska: errors.New("baza je zaključana")}
		p := novaPostavaStadija(t, kv)
		sviIsti(t, p.alati(t, p.prov), izvanredna+"|not_checked|"+service.RazlogProvjeraNeRadi)
		if p.prikaz(t).popis != "Izvanredna obrana · nije provjereno" {
			t.Error("popis letava nije u slučaju C")
		}
	})
	t.Run("izuzeta letva bez kvara: nije provjereno samo u alatima", func(t *testing.T) {
		kv := &kvaroviZadani{izuzete: map[string]bool{}}
		p := novaPostavaStadija(t, kv)
		kv.izuzete[p.luka.Code] = true
		sviIsti(t, p.alati(t, p.prov), izvanredna+"|not_checked|"+service.RazlogIzuzeteLetve)
		if p.prikaz(t).popis != "Izvanredna obrana" {
			t.Error("zaslon uz izuzetu letvu bez kvara ne smije pisati dodatak")
		}
	})
	t.Run("računalo bez provjere", func(t *testing.T) {
		p := novaPostavaStadija(t, &kvaroviZadani{})
		bez := service.NovaProvjeraKvara(nil, p.oznake.ZaLetvu, p.ocitanja).UzPopise(p.oznake.PoLetvama, p.ocitanja)
		for ime, prov := range map[string]*service.ProvjeraKvara{"bez prepoznavanja": bez, "alati bez provjere": nil} {
			v := p.alati(t, prov)
			if want := izvanredna + "|not_checked|" + service.RazlogRacunaloBezProvjere; v.zadnje != want || v.ocitanje != want || v.letva != want {
				t.Errorf("%s: %+v", ime, v)
			}
		}
	})
	t.Run("0: uređaj radi", func(t *testing.T) {
		p := novaPostavaStadija(t, &kvaroviZadani{})
		sviIsti(t, p.alati(t, p.prov), bezKvara)
	})
	t.Run("0: ručno očitanje usred kvara, kad provjera ne radi i na izuzetoj letvi", func(t *testing.T) {
		for ime, kv := range map[string]*kvaroviZadani{"oznaka": {}, "greška": {greska: errors.New("baza je zaključana")},
			"izuzeta letva": {izuzete: map[string]bool{}}} {
			p := novaPostavaStadija(t, kv)
			switch ime {
			case "oznaka":
				p.oznaci(t)
			case "izuzeta letva":
				kv.izuzete[p.luka.Code] = true
			}
			p.rucno(t)
			if v := p.alati(t, p.prov); v.zadnje != bezKvara || v.ocitanje != bezKvara || v.letva != bezKvara {
				t.Errorf("%s: %+v", ime, v)
			}
		}
	})
	t.Run("ispod praga: ni statusa", func(t *testing.T) {
		kv := &kvaroviZadani{greska: errors.New("baza je zaključana")}
		p := novaPostavaStadija(t, kv)
		cm := 250
		o := models.Reading{ID: uuid.New(), StationID: p.luka.ID.String(), MeasuredAt: p.sad.Add(-10 * time.Minute), LevelCm: &cm,
			Source: models.ReadingSourceImport, Origin: "hdv.voda.hr"}
		if _, err := p.ocitanja.ImportBatch(context.Background(), []models.Reading{o}); err != nil {
			t.Fatal(err)
		}
		if v := p.alati(t, p.prov); v.zadnje != "||" || v.ocitanje != "||" || v.letva != "ispod prvog praga||" {
			t.Errorf("%+v", v)
		}
	})
}

// mjerilaURazdoblju daju samo kvarove koji su trajali u traženom
// razdoblju, kao pravo prepoznavanje.
type mjerilaURazdoblju struct{ *kvaroviZadani }

func (m mjerilaURazdoblju) KvaroviRazdoblja(ctx context.Context, sifra string, od, do time.Time) ([]plato.Kvar, error) {
	sve, err := m.kvaroviZadani.KvaroviRazdoblja(ctx, sifra, od, do)
	var out []plato.Kvar
	for _, x := range sve {
		if x.Traje || (x.Do.After(od) && x.Od.Before(do)) {
			out = append(out, x)
		}
	}
	return out, err
}

// sviModuli: korisnik vidi sve module.
type sviModuli struct{}

func (sviModuli) Visibility(context.Context, *models.User, *models.UserPermissions) (models.Visibility, error) {
	return models.Visibility{}, nil
}

// Alati u A uzimaju isto zadnje dobro očitanje kao zaslon: ne vrijednost
// koja je čekala ili bila prepoznata kao kvar (B), i uz uređaj koji od
// oznake šuti. Kad se kvar ili zadnje dobro ne daju provjeriti, napomena
// to kaže, kao „· nije provjereno” na zaslonu.
func TestStadijUzKvarUAlatimaKaoZaslon(t *testing.T) {
	const redovnaIzDobrog = "prag redovne obrane|from_last_good|"
	t.Run("A: prepoznat kvar, pa oznaka", func(t *testing.T) {
		kv := &kvaroviZadani{}
		p := novaPostavaStadija(t, kv)
		stoji := 412
		var rds []models.Reading
		for h := 4; h >= 2; h-- {
			rds = append(rds, models.Reading{ID: uuid.New(), StationID: p.luka.ID.String(), MeasuredAt: p.sat.Add(-time.Duration(h) * time.Hour),
				LevelCm: &stoji, Source: models.ReadingSourceImport, Origin: "hdv.voda.hr"})
		}
		if _, err := p.ocitanja.ImportBatch(context.Background(), rds); err != nil {
			t.Fatal(err)
		}
		kv.prestali = map[string][]plato.Kvar{p.luka.Code: {{Vrsta: plato.Zaglavljen, Od: p.sat.Add(-4 * time.Hour), Do: p.sat.Add(-time.Hour), Cm: 412}}}
		p.prov = service.NovaProvjeraKvara(mjerilaURazdoblju{kv}, p.oznake.ZaLetvu, p.ocitanja).UzPopise(p.oznake.PoLetvama, p.ocitanja)
		p.oznaciOd(t, p.sat.Add(-time.Hour))
		v := p.alati(t, p.prov)
		if want := redovnaIzDobrog + service.RazlogKvaraOperatera; v.zadnje != want || v.letva != want || !v.odLetve {
			t.Errorf("get_latest_readings %q, get_station %q (od %v)", v.zadnje, v.letva, v.odLetve)
		}
	})
	t.Run("A: označeni uređaj koji šuti", func(t *testing.T) {
		p := novaPostavaStadija(t, &kvaroviZadani{})
		p.oznaciOd(t, p.sat)
		v := p.alati(t, p.prov)
		want := "prag izvanredne obrane|from_last_good|" + service.RazlogKvaraOperatera
		if v.zadnje != want || v.letva != want || !v.odZadnje || !v.odLetve {
			t.Errorf("get_latest_readings %q (od %v), get_station %q (od %v)", v.zadnje, v.odZadnje, v.letva, v.odLetve)
		}
	})
	t.Run("A: provjera ne radi", func(t *testing.T) {
		kv := &kvaroviZadani{}
		p := novaPostavaStadija(t, kv)
		kv.greska = errors.New("baza je zaključana")
		p.oznaci(t)
		v := p.alati(t, p.prov)
		if want := redovnaIzDobrog + service.RazlogKvaraOperatera + " · nije provjereno"; v.zadnje != want || v.letva != want {
			t.Errorf("get_latest_readings %q, get_station %q", v.zadnje, v.letva)
		}
	})
	t.Run("A: zadnje dobro se ne da pročitati", func(t *testing.T) {
		p := novaPostavaStadija(t, &kvaroviZadani{})
		p.prov.UzPopise(p.oznake.PoLetvama, dobraSGreskom{})
		p.oznaci(t)
		v := p.alati(t, p.prov)
		if want := "|not_checked|" + service.RazlogKvaraOperatera + " · nije provjereno"; v.zadnje != want {
			t.Errorf("get_latest_readings %q", v.zadnje)
		}
	})
}
