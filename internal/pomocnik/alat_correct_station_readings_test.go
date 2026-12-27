package pomocnik

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"gocop/internal/models"
	"gocop/internal/repository"
)

// Ispravak preuzetih očitanja (Odluke (10. 12. 2026.)). Letve, izvor i
// brojevi su izmišljeni.

const izvorProbe = "izmisljeni.izvor"

// okolinaPreuzetih je okolina Registara s preuzetim očitanjima i servisom
// koji ima alate za upis
type okolinaPreuzetih struct {
	*okolinaRegistara
	repo *repository.ReadingRepository
	s    *Servis
	sad  time.Time
}

func novaOkolinaPreuzetih(t *testing.T) *okolinaPreuzetih {
	t.Helper()
	o := &okolinaPreuzetih{okolinaRegistara: novaOkolinaRegistara(t), sad: time.Date(2026, 3, 20, 8, 0, 0, 0, time.UTC)}
	o.repo = repository.NewReadingRepository(o.baza, o.knjiga)
	s, err := Novi(Postavke{Moduli: o.moduli, Zapis: NoviZapisPoziva(o.baza),
		Alati: AlatiUpisa(IzvoriUpisa{Letve: o.letve, Vode: o.vode, Uredjivanje: o.letve, VodaLetve: o.vode,
			Prijedlozi: NoviPrijedlozi(func() time.Time { return o.sad }), Ispravak: o.repo, Podrijetla: []string{izvorProbe}})})
	if err != nil {
		t.Fatal(err)
	}
	o.s = s
	return o
}

// preuzmi upisuje preuzeta očitanja letve od 2. 3. 2026. u 00 h, sat po
// sat, s vodostajem i protokom
func (o *okolinaPreuzetih) preuzmi(t *testing.T, st *models.Station, cm []int, q []float64) []models.Reading {
	t.Helper()
	var rds []models.Reading
	for i := range cm {
		rd := models.Reading{ID: uuid.New(), StationID: st.ID.String(), MeasuredAt: satProbe(i), LevelCm: new(cm[i]),
			Source: models.ReadingSourceImport, Origin: izvorProbe}
		if q != nil {
			rd.FlowM3s, rd.FlowMethod = new(q[i]), models.FlowMethodDrugo
		}
		rds = append(rds, rd)
	}
	if _, err := o.repo.ImportBatch(context.Background(), rds); err != nil {
		t.Fatal(err)
	}
	return rds
}

func satProbe(h int) time.Time { return time.Date(2026, 3, 2, h, 0, 0, 0, models.Zagreb).UTC() }

func (o *okolinaPreuzetih) cm(t *testing.T, id uuid.UUID) *int {
	t.Helper()
	rd, err := o.repo.Get(context.Background(), id)
	if err != nil || rd == nil {
		t.Fatalf("očitanje %s: %v", id, err)
	}
	return rd.LevelCm
}

// pozoviIspravakOcitanja zove alat kao /mcp
func pozoviIspravakOcitanja[T any](t *testing.T, s *Servis, k Korisnik, ulaz string) (T, error) {
	t.Helper()
	var out T
	rez, err := s.Pozovi(context.Background(), k, imeIspravkaOcitanja, json.RawMessage(ulaz), IzvorMCP)
	if err != nil {
		return out, err
	}
	b, err := json.Marshal(rez)
	if err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(b, &out); err != nil {
		t.Fatal(err)
	}
	return out, nil
}

func TestIspravakVodostajaKrozPomocnika(t *testing.T) {
	o := novaOkolinaPreuzetih(t)
	rds := o.preuzmi(t, o.ravnica, []int{210, 812, 214, 815}, nil)
	k := upisniKorisnik(korisnik("admin", true))
	ulaz := `{"stations":["p-ravnica"],"from":"2026-03-02","to":"2026-03-02","quantity":"level","action":"replace",` +
		`"condition":"out_of_range","max":500,"series":[{"time":"2026-03-02T01:00","value":212},{"time":"2026-03-02T03:00","value":216}]}`

	if _, err := pozoviIspravakOcitanja[PrijedlogIspravkaOcitanjaJa](t, o.s, upisniKorisnik(korisnik("ivo", false)), ulaz); err == nil ||
		!strings.Contains(err.Error(), "samo globalni administrator") {
		t.Fatalf("bez globalnog administratora: %v", err)
	}
	p, err := pozoviIspravakOcitanja[PrijedlogIspravkaOcitanjaJa](t, o.s, k, ulaz)
	if err != nil {
		t.Fatal(err)
	}
	if p.Proposal == "" || p.Total != 2 || len(p.Stations) != 1 || p.Stations[0].Replace != 2 || p.Stations[0].Unchanged != 2 {
		t.Fatalf("prijedlog %+v", p)
	}
	// uz vodostaj primjeri staro → novo idu uvijek
	if e := p.Stations[0].Examples; len(e) != 2 || *e[0].Old != 812 || *e[0].New != 212 || !e[0].Time.Equal(satProbe(1)) {
		t.Errorf("primjeri %+v", e)
	}
	if v := o.cm(t, rds[1].ID); *v != 812 {
		t.Fatal("upisano bez potvrde")
	}

	u, err := pozoviIspravakOcitanja[UpisIspravkaOcitanjaJa](t, o.s, k, `{"proposal":"`+p.Proposal+`","confirm":true}`)
	if err != nil {
		t.Fatal(err)
	}
	if u.Total != 2 || u.Correction != p.Proposal || len(u.Stations) != 1 || u.Stations[0].Count != 2 ||
		!strings.Contains(u.Note, "restore") {
		t.Errorf("upis %+v", u)
	}
	if v := o.cm(t, rds[3].ID); *v != 216 {
		t.Errorf("zamijenjeno %d", *v)
	}
	if tr := u.Trag(); tr != "correct_station_readings replace level "+p.Proposal+": p-ravnica 2" {
		t.Errorf("trag %q", tr)
	}
	// potvrda vrijedi jednom
	if _, err := pozoviIspravakOcitanja[UpisIspravkaOcitanjaJa](t, o.s, k, `{"proposal":"`+p.Proposal+`","confirm":true}`); !errors.Is(err, ErrPrijedlog) {
		t.Errorf("druga potvrda: %v", err)
	}

	// vraćanje tog ispravka
	vrati := `{"stations":["p-ravnica"],"from":"2026-03-02","to":"2026-03-02","quantity":"level","action":"restore","correction":"` +
		p.Proposal + `"}`
	pv, err := pozoviIspravakOcitanja[PrijedlogIspravkaOcitanjaJa](t, o.s, k, vrati)
	if err != nil || pv.Total != 2 || pv.Stations[0].Restore != 2 || *pv.Stations[0].Examples[1].New != 815 {
		t.Fatalf("prijedlog vraćanja %+v %v", pv, err)
	}
	if _, err := pozoviIspravakOcitanja[UpisIspravkaOcitanjaJa](t, o.s, k, `{"proposal":"`+pv.Proposal+`","confirm":true}`); err != nil {
		t.Fatal(err)
	}
	if v := o.cm(t, rds[1].ID); *v != 812 {
		t.Errorf("vraćeno %d", *v)
	}
	if pv, err := pozoviIspravakOcitanja[PrijedlogIspravkaOcitanjaJa](t, o.s, k, vrati); err != nil || pv.Total != 0 || pv.Proposal != "" ||
		pv.Stations[0].AlreadyRestored != 2 {
		t.Errorf("drugo vraćanje %+v %v", pv, err)
	}
}

// Vraćanje poništava i ono što je netko upisao poslije ispravka: prijedlog to
// kaže upozorenjem, a primjer pokaže što je na očitanju sada. Kad se to
// promijeni između prijedloga i potvrde, ništa se ne upisuje.
func TestVracanjeUpozoravaNaKasnijuIzmjenu(t *testing.T) {
	o := novaOkolinaPreuzetih(t)
	rds := o.preuzmi(t, o.ravnica, []int{210, 812, 214, 815}, nil)
	k := upisniKorisnik(korisnik("admin", true))
	p, err := pozoviIspravakOcitanja[PrijedlogIspravkaOcitanjaJa](t, o.s, k, `{"stations":["p-ravnica"],"from":"2026-03-02","to":"2026-03-02",`+
		`"quantity":"level","action":"replace","condition":"out_of_range","max":500,`+
		`"series":[{"time":"2026-03-02T01:00","value":212},{"time":"2026-03-02T03:00","value":216}]}`)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := pozoviIspravakOcitanja[UpisIspravkaOcitanjaJa](t, o.s, k, `{"proposal":"`+p.Proposal+`","confirm":true}`); err != nil {
		t.Fatal(err)
	}
	upisi := func(cm int) {
		t.Helper()
		rd, err := o.repo.Get(context.Background(), rds[3].ID)
		if err != nil {
			t.Fatal(err)
		}
		rd.LevelCm = &cm
		if err := o.repo.Update(context.Background(), rd); err != nil {
			t.Fatal(err)
		}
	}
	upisi(333)
	vrati := `{"stations":["p-ravnica"],"from":"2026-03-02","to":"2026-03-02","quantity":"level","action":"restore"}`
	pv, err := pozoviIspravakOcitanja[PrijedlogIspravkaOcitanjaJa](t, o.s, k, vrati)
	if err != nil || pv.Total != 2 || pv.Stations[0].LaterEdits != 1 || len(pv.Warnings) != 1 || !strings.Contains(pv.Warnings[0], "poništava i tu izmjenu") {
		t.Fatalf("prijedlog vraćanja %+v %v", pv, err)
	}
	// promijenjeno očitanje je prvo među primjerima
	e := pv.Stations[0].Examples
	if len(e) != 2 || !e[0].Later || *e[0].Old != 333 || *e[0].New != 815 || e[1].Later || *e[1].Old != 212 || *e[1].New != 812 {
		t.Errorf("primjeri %+v", e)
	}
	upisi(334)
	if _, err := pozoviIspravakOcitanja[UpisIspravkaOcitanjaJa](t, o.s, k, `{"proposal":"`+pv.Proposal+`","confirm":true}`); !errors.Is(err, ErrPrijedlog) {
		t.Errorf("potvrda poslije nove izmjene: %v", err)
	}
	if v := o.cm(t, rds[3].ID); *v != 334 {
		t.Errorf("izmjena je prepisana: %d", *v)
	}
}

func TestIspravakProtokaKrozPomocnika(t *testing.T) {
	o := novaOkolinaPreuzetih(t)
	rds := o.preuzmi(t, o.ravnica, []int{410, 420, 120}, []float64{1, 1180.5, 3})
	k := upisniKorisnik(korisnik("admin", true))
	csv := `"Station code","Time (UTC)",Q\n"X1","2026-03-01 23:00",1001.2\n"X1","2026-03-02 00:00",1180\n"X1","2026-03-02 01:00",300\n`
	ulaz := `{"stations":["p-ravnica"],"from":"2026-03-02","to":"2026-03-02","quantity":"flow","action":"replace","condition":"all","danubehis_csv":"` +
		strings.ReplaceAll(csv, `"`, `\"`) + `"`
	p, err := pozoviIspravakOcitanja[PrijedlogIspravkaOcitanjaJa](t, o.s, k, ulaz+`}`)
	if err != nil {
		t.Fatal(err)
	}
	// samo krivo pročitan protok, i bez show_values bez primjera
	if p.Total != 1 || p.Stations[0].Examples != nil || len(p.Warnings) == 0 || !strings.Contains(p.Warnings[0], "DanubeHIS") {
		t.Fatalf("prijedlog %+v", p)
	}
	if p, err = pozoviIspravakOcitanja[PrijedlogIspravkaOcitanjaJa](t, o.s, k, ulaz+`,"show_values":true}`); err != nil || len(p.Stations[0].Examples) != 1 {
		t.Fatalf("s vrijednostima %+v %v", p, err)
	}
	// očitanje se promijenilo nakon prijedloga: ništa se ne upisuje
	promijenjeno := rds[0]
	promijenjeno.FlowM3s = new(2.0)
	if err := o.repo.Update(context.Background(), &promijenjeno); err != nil {
		t.Fatal(err)
	}
	if _, err := pozoviIspravakOcitanja[UpisIspravkaOcitanjaJa](t, o.s, k, `{"proposal":"`+p.Proposal+`","confirm":true}`); !errors.Is(err, ErrPrijedlog) ||
		!strings.Contains(err.Error(), "promijenila") {
		t.Errorf("zastario prijedlog: %v", err)
	}

	// brisanje protoka koji se od niza razlikuje više od praga
	ulaz = `{"stations":["p-ravnica"],"from":"2026-03-02","to":"2026-03-02","quantity":"flow","action":"clear",` +
		`"condition":"differs_from","threshold":100,"series":[{"time":"2026-03-02T02:00","value":300}]}`
	if p, err = pozoviIspravakOcitanja[PrijedlogIspravkaOcitanjaJa](t, o.s, k, ulaz); err != nil || p.Total != 1 || p.Stations[0].Remove != 1 {
		t.Fatalf("brisanje %+v %v", p, err)
	}
	if _, err := pozoviIspravakOcitanja[UpisIspravkaOcitanjaJa](t, o.s, k, `{"proposal":"`+p.Proposal+`","confirm":true}`); err != nil {
		t.Fatal(err)
	}
	if rd, err := o.repo.Get(context.Background(), rds[2].ID); err != nil || rd.FlowM3s != nil || *rd.LevelCm != 120 {
		t.Errorf("obrisan protok %+v %v", rd, err)
	}
}

// Ulaz koji alat odbija prije prijedloga, s porukom što poslati
func TestIspravakOdbijaUlaz(t *testing.T) {
	o := novaOkolinaPreuzetih(t)
	k := upisniKorisnik(korisnik("admin", true))
	osnova := `"stations":["p-ravnica"],"from":"2026-03-02","to":"2026-03-02"`
	dugo := `X1,2026-03-02 00:00,1` + strings.Repeat(" ", najviseBajtovaDanubeHIS)
	for ulaz, dio := range map[string]string{
		`"quantity":"level","action":"clear","condition":"all"`:                                          "samo protok",
		`"quantity":"depth","action":"remove","condition":"all"`:                                         "quantity",
		`"quantity":"level","action":"erase","condition":"all"`:                                          "action",
		`"quantity":"level","action":"remove","condition":"some"`:                                        "condition",
		`"quantity":"level","action":"remove","condition":"out_of_range"`:                                "min, max",
		`"quantity":"level","action":"remove","condition":"out_of_range","min":5,"max":5`:                "manji od max",
		`"quantity":"level","action":"remove","condition":"differs_from","threshold":5`:                  "drugi izvor",
		`"quantity":"level","action":"replace","condition":"all"`:                                        "drugi izvor",
		`"quantity":"level","action":"restore","condition":"all"`:                                        "ne šalje se uz uvjet",
		`"quantity":"level","action":"remove","condition":"all","correction":"p-x"`:                      "samo uz restore",
		`"quantity":"level","action":"replace","condition":"all","danubehis_csv":"a"`:                    "samo protok",
		`"quantity":"flow","action":"replace","condition":"all","danubehis_csv":"a,b,c"`:                 "ne da pročitati",
		`"quantity":"flow","action":"replace","condition":"all","danubehis_csv":"` + dugo + `"`:          "4 MB",
		`"quantity":"level","action":"replace","condition":"all","series":[{"time":"jučer","value":1}]`:  "nije u obliku",
		`"quantity":"level","action":"replace","condition":"all","series":[{"time":"2026-03-02T01:00"}]`: "value",
	} {
		_, err := pozoviIspravakOcitanja[PrijedlogIspravkaOcitanjaJa](t, o.s, k, `{`+osnova+`,`+ulaz+`}`)
		if err == nil || !strings.Contains(err.Error(), dio) {
			t.Errorf("%s: %v", ulaz, err)
		}
	}
	for ulaz, dio := range map[string]string{
		`"stations":[],"from":"2026-03-02","to":"2026-03-02"`:                             "od 1 do 20",
		`"stations":["nema-je"],"from":"2026-03-02","to":"2026-03-02"`:                    "list_stations",
		`"stations":["p-ravnica"],"from":"2026-03-03","to":"2026-03-02"`:                  "nakon početka",
		`"stations":["p-ravnica"],"from":"2025-01-01","to":"2026-03-02"`:                  "366 dana",
		`"stations":["p-ravnica"],"from":"2026-03-02","to":"2026-03-18"`:                  "starija od 3 dana",
		`"stations":["p-ravnica"],"from":"jučer","to":"2026-03-02"`:                       "nije u obliku",
		`"stations":["p-ravnica"],"from":"2026-03-02","to":"sutra"`:                       "nije u obliku",
		`"stations":["p-ravnica"],"from":"2026-03-02","to":"2026-03-02","proposal":"p-x"`: "confirm=true",
	} {
		_, err := pozoviIspravakOcitanja[PrijedlogIspravkaOcitanjaJa](t, o.s, k, `{`+ulaz+`,"quantity":"level","action":"remove","condition":"all"}`)
		if err == nil || !strings.Contains(err.Error(), dio) {
			t.Errorf("%s: %v", ulaz, err)
		}
	}
	var mnogo []string
	for i := range najviseLetavaIspravka + 1 {
		mnogo = append(mnogo, fmt.Sprintf("%q", fmt.Sprint("l", i)))
	}
	if _, err := pozoviIspravakOcitanja[PrijedlogIspravkaOcitanjaJa](t, o.s, k, `{"stations":[`+strings.Join(mnogo, ",")+
		`],"from":"2026-03-02","to":"2026-03-02","quantity":"level","action":"remove","condition":"all"}`); err == nil {
		t.Error("previše letava")
	}
	if p, err := pozoviIspravakOcitanja[PrijedlogIspravkaOcitanjaJa](t, o.s, k, `{`+osnova+`,"quantity":"level","action":"remove","condition":"all"}`); err != nil ||
		p.Total != 0 || p.Proposal != "" || !strings.Contains(p.Note, "Ništa") {
		t.Errorf("bez očitanja %+v %v", p, err)
	}
}

func TestRasporediPrimjere(t *testing.T) {
	var svi []PrimjerIspravkaJa
	for i := range 45 {
		svi = append(svi, PrimjerIspravkaJa{Time: satProbe(i)})
	}
	if r := rasporediPrimjere(svi); len(r) != primjeraPoLetvi || !r[0].Time.Equal(satProbe(0)) || !r[19].Time.Equal(satProbe(42)) {
		t.Errorf("%d primjera, zadnji %v", len(r), r[len(r)-1].Time)
	}
}

// kvarIspravka je baza očitanja koja pri potvrdi javlja zadanu grešku:
// plan nakon prvog (planGreska) ili upis (greska)
type kvarIspravka struct {
	IspravakPreuzetih
	planova    *int
	planGreska bool
	greska     error
}

func (k kvarIspravka) PlanIspravka(ctx context.Context, isp repository.IspravakOcitanja, p []string) ([]repository.StavkaIspravka, []repository.BrojIspravka, error) {
	*k.planova++
	if k.planGreska && *k.planova > 1 {
		return nil, nil, errors.New("baza je zauzeta")
	}
	return k.IspravakPreuzetih.PlanIspravka(ctx, isp, p)
}

func (k kvarIspravka) IspraviPreuzeta(context.Context, repository.IspravakOcitanja, []repository.StavkaIspravka, string, time.Time) error {
	return k.greska
}

func TestIspravakGreskePotvrde(t *testing.T) {
	o := novaOkolinaPreuzetih(t)
	o.preuzmi(t, o.ravnica, []int{812}, nil)
	k := upisniKorisnik(korisnik("admin", true))
	ulaz := `{"stations":["p-ravnica"],"from":"2026-03-02","to":"2026-03-02","quantity":"level","action":"remove","condition":"all"}`
	for _, sl := range []struct {
		kvar kvarIspravka
		dio  string
	}{
		{kvarIspravka{greska: repository.ErrIspravakZastario}, "promijenila"},
		{kvarIspravka{greska: errors.New("disk je pun")}, "greške na ovom računalu"},
		{kvarIspravka{planGreska: true}, "greške na ovom računalu"},
	} {
		sl.kvar.IspravakPreuzetih, sl.kvar.planova = o.repo, new(0)
		s, err := Novi(Postavke{Moduli: o.moduli, Zapis: NoviZapisPoziva(o.baza), Alati: AlatiUpisa(IzvoriUpisa{Letve: o.letve,
			Prijedlozi: NoviPrijedlozi(func() time.Time { return o.sad }), Ispravak: sl.kvar, Podrijetla: []string{izvorProbe}})})
		if err != nil {
			t.Fatal(err)
		}
		p, err := pozoviIspravakOcitanja[PrijedlogIspravkaOcitanjaJa](t, s, k, ulaz)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := pozoviIspravakOcitanja[UpisIspravkaOcitanjaJa](t, s, k, `{"proposal":"`+p.Proposal+`","confirm":true}`); err == nil ||
			!strings.Contains(err.Error(), sl.dio) {
			t.Errorf("%+v: %v", sl.kvar, err)
		}
	}
	// bez spojene baze očitanja
	s, err := Novi(Postavke{Moduli: o.moduli, Zapis: NoviZapisPoziva(o.baza), Alati: AlatiUpisa(IzvoriUpisa{Letve: o.letve})})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := pozoviIspravakOcitanja[PrijedlogIspravkaOcitanjaJa](t, s, k, ulaz); err == nil {
		t.Error("bez baze očitanja")
	}
}

// Stariji zapis o ispravku bez broja: vraćanje ga broji i kaže zašto
func TestVracanjeStarijegZapisa(t *testing.T) {
	o := novaOkolinaPreuzetih(t)
	if _, err := o.baza.Exec(`INSERT INTO odbacena_ocitanja (id, letva, kad, polje, izvor, opis, zabiljezeno)
		VALUES ('stari', ?, ?, ?, ?, 'ispravak vodostaja', CURRENT_TIMESTAMP)`, models.Reading{StationID: o.ravnica.ID.String()}.GaugeKey(),
		satProbe(3), models.PoljeIspravakVodostaja, izvorProbe); err != nil {
		t.Fatal(err)
	}
	k := upisniKorisnik(korisnik("admin", true))
	p, err := pozoviIspravakOcitanja[PrijedlogIspravkaOcitanjaJa](t, o.s, k,
		`{"stations":["p-ravnica"],"from":"2026-03-02","to":"2026-03-02","quantity":"level","action":"restore"}`)
	if err != nil || p.Total != 0 || p.Stations[0].NotRestorable != 1 || len(p.Warnings) != 1 || !strings.Contains(p.Warnings[0], "ne može vratiti") {
		t.Errorf("%+v %v", p, err)
	}
}
