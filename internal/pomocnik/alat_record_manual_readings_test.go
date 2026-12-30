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

// servisRucnih je servis s alatima za upis nad očitanjima okoline; upis
// može biti podmetnut
func (o *okolinaRegistara) servisRucnih(t *testing.T, upis UpisOcitanja) *Servis {
	t.Helper()
	if upis == nil {
		upis = o.ocitanja
	}
	s, err := Novi(Postavke{Moduli: o.moduli, Zapis: NoviZapisPoziva(o.baza),
		Alati: AlatiUpisa(IzvoriUpisa{Letve: o.letve, Vode: o.vode, Uredjivanje: o.letve, VodaLetve: o.vode, Ocitanja: upis})})
	if err != nil {
		t.Fatal(err)
	}
	return s
}

// pozoviRucna zove record_manual_readings kao /mcp
func pozoviRucna[T any](t *testing.T, s *Servis, k Korisnik, ulaz string) (T, error) {
	t.Helper()
	var out T
	rez, err := s.Pozovi(context.Background(), k, "record_manual_readings", json.RawMessage(ulaz), IzvorMCP)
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

// upisiOcitanje upisuje izmišljeno očitanje letve mimo servisa
func (o *okolinaRegistara) upisiOcitanje(t *testing.T, st *models.Station, kad time.Time, cm int, izvor string, sirovo *int) {
	t.Helper()
	rd := models.Reading{ID: uuid.New(), StationID: st.ID.String(), MeasuredAt: kad.UTC(), LevelCm: &cm, Source: izvor, SirovoCm: sirovo}
	if err := repository.NewReadingRepository(o.baza, o.knjiga).Create(context.Background(), &rd); err != nil {
		t.Fatal(err)
	}
}

// uVrijeme je trenutak kako ga model šalje
func uVrijeme(t time.Time) string { return t.In(models.Zagreb).Format(time.RFC3339) }

func TestRecordManualReadings(t *testing.T) {
	o := novaOkolinaRegistara(t)
	s := o.servisRucnih(t, nil)
	k := upisniKorisnik(korisnik("admin", true))
	jutro := time.Now().Truncate(time.Minute).Add(-3 * time.Hour)
	juce := jutro.Add(-24 * time.Hour)
	sirovo := 333
	o.upisiOcitanje(t, o.ravnica, jutro.Add(10*time.Minute), 340, models.ReadingSourceImport, &sirovo)
	o.upisiOcitanje(t, o.ravnica, juce, 305, models.ReadingSourceManual, nil)

	ulaz := fmt.Sprintf(`{"station":"Ravnica","observer":"Ivo Izmišljeni","readings":[{"at":%q,"cm":312},{"at":%q,"cm":305}]}`,
		uVrijeme(jutro), uVrijeme(juce))
	p, err := pozoviRucna[PrijedlogRucnihJa](t, s, k, ulaz)
	if err != nil {
		t.Fatal(err)
	}
	if p.Proposal == "" || len(p.WillAdd) != 1 || len(p.Skipped) != 1 || p.Skipped[0].SkipReason != "već upisano" || p.Observer != "Ivo Izmišljeni" {
		t.Fatalf("prijedlog %+v", p)
	}
	if r := p.WillAdd[0]; r.ManualCm != 312 || r.DeviceCm == nil || *r.DeviceCm != 333 || *r.DifferCm != -21 {
		t.Errorf("novo očitanje %+v", r)
	}
	if c := p.Correction; c == nil || c.NowCm != 7 || c.AfterCm != -21 || !c.NeedsFieldCheck || c.TooBig {
		t.Errorf("ispravak %+v", c)
	}
	if !strings.Contains(p.Note, "novi ispravak mjernog uređaja -21 cm (sad +7 cm)") || !strings.Contains(p.Note, "1 se preskače") {
		t.Errorf("napomena %q", p.Note)
	}
	pocetno := o.brojRucnih(t)

	u, err := pozoviRucna[UpisRucnihJa](t, s, k, `{"proposal":"`+p.Proposal+`","confirm":true}`)
	if err != nil {
		t.Fatal(err)
	}
	if len(u.Added) != 1 || u.Skipped != 1 || !strings.Contains(u.Note, "pomoćnik preko MCP-a") || !strings.Contains(u.Note, "1 je preskočeno") {
		t.Errorf("upis %+v", u)
	}
	var izvor, korisnikID, ocitao string
	if err := o.baza.QueryRow(`SELECT origin, user_id, observer FROM readings WHERE station_id = ? AND source = ? AND level_cm = 312`,
		o.ravnica.ID.String(), models.ReadingSourceManual).Scan(&izvor, &korisnikID, &ocitao); err != nil {
		t.Fatal(err)
	}
	if izvor != models.ReadingOriginPomocnik || korisnikID != k.User.ID.String() || ocitao != "Ivo Izmišljeni" {
		t.Errorf("upisano: %s, %s, %s", izvor, korisnikID, ocitao)
	}
	if (models.Reading{Origin: izvor}).OriginLabel() != "pomoćnik preko MCP-a" {
		t.Error("natpis izvora")
	}
	var trag string
	if err := o.baza.QueryRow(`SELECT ulaz FROM pomocnik_pozivi ORDER BY id DESC LIMIT 1`).Scan(&trag); err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(trag, "record_manual_readings p-ravnica: upisano 1 (") || !strings.HasSuffix(trag, "=312), preskočeno 1") {
		t.Errorf("trag %q", trag)
	}

	// isti poziv ponovno: sve je već upisano
	isto, err := pozoviRucna[PrijedlogRucnihJa](t, s, k, ulaz)
	if err != nil || isto.Proposal != "" || len(isto.WillAdd) != 0 || len(isto.Skipped) != 2 || !strings.Contains(isto.Note, "već upisana") {
		t.Errorf("ponovni poziv %+v, %v", isto, err)
	}
	if n := o.brojRucnih(t); n != pocetno+1 {
		t.Errorf("%d ručnih nakon upisa i ponovnog poziva, prije %d", n, pocetno)
	}
}

// brojRucnih je broj ručnih očitanja Ravnice
func (o *okolinaRegistara) brojRucnih(t *testing.T) int {
	t.Helper()
	var n int
	if err := o.baza.QueryRow(`SELECT COUNT(*) FROM readings WHERE station_id = ? AND source = ?`, o.ravnica.ID.String(),
		models.ReadingSourceManual).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

// Ispravak se ne javlja kad očitanje nije novije od zadnjeg ručnog, kad je
// starije od deset dana ili kad uz njega nema mjernog uređaja
func TestRecordManualReadingsBezIspravka(t *testing.T) {
	o := novaOkolinaRegistara(t)
	s := o.servisRucnih(t, nil)
	k := upisniKorisnik(korisnik("admin", true))
	sad := time.Now().Truncate(time.Minute)
	sirovo := 200
	o.upisiOcitanje(t, o.ravnica, sad.Add(-5*time.Hour), 200, models.ReadingSourceImport, &sirovo)
	o.upisiOcitanje(t, o.ravnica, sad.Add(-1*time.Hour), 201, models.ReadingSourceManual, nil)
	for _, kad := range []time.Time{sad.Add(-2 * time.Hour), sad.AddDate(0, 0, -12), sad.Add(-30 * time.Minute)} {
		p, err := pozoviRucna[PrijedlogRucnihJa](t, s, k, fmt.Sprintf(`{"station":"p-ravnica","readings":[{"at":%q,"cm":210}]}`, uVrijeme(kad)))
		if err != nil {
			t.Fatal(err)
		}
		if p.Correction != nil || strings.Contains(p.Note, "ispravak") {
			t.Errorf("%v: ispravak %+v", kad, p.Correction)
		}
		if p.Observer != "Ana Anić" {
			t.Errorf("očitao %q", p.Observer)
		}
	}
}

func TestRecordManualReadingsOdbijenice(t *testing.T) {
	o := novaOkolinaRegistara(t)
	s := o.servisRucnih(t, nil)
	admin := upisniKorisnik(korisnik("admin", true))
	sad := time.Now().Truncate(time.Minute)
	pocetno := o.brojRucnih(t)

	preglednik := upisniKorisnik(korisnik("preglednik", false, preglednikSektora()))
	if _, err := pozoviRucna[PrijedlogRucnihJa](t, s, preglednik, fmt.Sprintf(`{"station":"p-ravnica","readings":[{"at":%q,"cm":1}]}`,
		uVrijeme(sad))); err == nil || !strings.Contains(err.Error(), "nema pravo upisati ručno očitanje na letvi Ravnica") {
		t.Errorf("bez prava: %v", err)
	}

	mnogo := make([]string, NajviseRucnih+1)
	for i := range mnogo {
		mnogo[i] = fmt.Sprintf(`{"at":%q,"cm":100}`, uVrijeme(sad.Add(-time.Duration(i)*time.Hour)))
	}
	for _, slucaj := range []struct{ ulaz, poruka string }{
		{`{"station":"p-ravnica","readings":[]}`, "od 1 do 50"},
		{`{"station":"p-ravnica","readings":[` + strings.Join(mnogo, ",") + `]}`, "poslano je 51"},
		{fmt.Sprintf(`{"station":"p-ravnica","readings":[{"at":%q}]}`, uVrijeme(sad)), "Očitanje 1 nema vodostaj: pošalji cm ili kotu vode (elevation_m). Ništa nije upisano."},
		{`{"station":"p-ravnica","readings":[{"at":"jučer ujutro","cm":100}]}`, "nije u obliku"},
		{fmt.Sprintf(`{"station":"p-ravnica","readings":[{"at":%q,"cm":100}]}`, uVrijeme(sad.AddDate(0, 0, 2))), "Očitanje 1 (" + uVrijeme(sad.AddDate(0, 0, 2)) + "): "},
		{fmt.Sprintf(`{"station":"p-ravnica","readings":[{"at":%q,"cm":100},{"at":%q,"cm":99999}]}`, uVrijeme(sad), uVrijeme(sad.Add(-time.Hour))),
			"Očitanje 2 (" + uVrijeme(sad.Add(-time.Hour)) + "): vodostaj 99999 cm"},
		{fmt.Sprintf(`{"station":"p-ravnica","readings":[{"at":%q,"cm":1},{"at":%q,"cm":2}]}`, uVrijeme(sad), uVrijeme(sad)),
			"Vrijeme " + uVrijeme(sad) + " je dvaput u popisu. Ništa nije upisano; pošalji svako vrijeme jednom."},
		{fmt.Sprintf(`{"station":"p-ravnica","observer":%q,"readings":[{"at":%q,"cm":1}]}`, strings.Repeat("a", 301), uVrijeme(sad)), "observer"},
		{`{"station":"nema-je","readings":[]}`, "nema"},
		{`{"station":"p-ravnica","readings":"312"}`, ""},
		{`{"proposal":"p-nepoznat","confirm":true}`, "ne vrijedi"},
		{`{"station":"p-ravnica","confirm":true}`, "bez proposal"},
	} {
		if _, err := pozoviRucna[PrijedlogRucnihJa](t, s, admin, slucaj.ulaz); err == nil || !strings.Contains(err.Error(), slucaj.poruka) ||
			strings.Contains(err.Error(), "..") {
			t.Errorf("%.80s: %v", slucaj.ulaz, err)
		}
	}
	if n := o.brojRucnih(t); n != pocetno {
		t.Errorf("odbijenice su upisale %d", n-pocetno)
	}
}

// pukniNaDrugom: upis drugog očitanja pukne, a čitanje može puknuti
type pukniNaDrugom struct {
	UpisOcitanja
	upisano  int
	listaPuc bool
}

func (p *pukniNaDrugom) Create(ctx context.Context, perms *models.UserPermissions, rd *models.Reading) error {
	if p.upisano == 1 {
		return errors.New("baza je zaključana")
	}
	p.upisano++
	return p.UpisOcitanja.Create(ctx, perms, rd)
}

func (p *pukniNaDrugom) List(ctx context.Context, f repository.ReadingFilter) ([]models.Reading, error) {
	if p.listaPuc {
		return nil, errors.New("baza je zaključana")
	}
	return p.UpisOcitanja.List(ctx, f)
}

func TestRecordManualReadingsNapola(t *testing.T) {
	o := novaOkolinaRegistara(t)
	puc := &pukniNaDrugom{UpisOcitanja: o.ocitanja}
	s := o.servisRucnih(t, puc)
	k := upisniKorisnik(korisnik("admin", true))
	sad := time.Now().Truncate(time.Minute)
	p, err := pozoviRucna[PrijedlogRucnihJa](t, s, k, fmt.Sprintf(`{"station":"p-ravnica","readings":[{"at":%q,"cm":101},{"at":%q,"cm":102}]}`,
		uVrijeme(sad.Add(-2*time.Hour)), uVrijeme(sad.Add(-time.Hour))))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := pozoviRucna[UpisRucnihJa](t, s, k, `{"proposal":"`+p.Proposal+`","confirm":true}`); err == nil ||
		!strings.Contains(err.Error(), "Prije njega upisano je 1") {
		t.Errorf("napola: %v", err)
	}
	var trag string
	if err := o.baza.QueryRow(`SELECT ulaz FROM pomocnik_pozivi ORDER BY id DESC LIMIT 1`).Scan(&trag); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(trag, "upisano 1 (") || !strings.Contains(trag, "=101)") {
		t.Errorf("trag napola upisanog %q", trag)
	}

	// čitanje postojećih pukne: ni prijedloga ni upisa
	p, err = pozoviRucna[PrijedlogRucnihJa](t, s, k, fmt.Sprintf(`{"station":"p-ravnica","readings":[{"at":%q,"cm":103}]}`,
		uVrijeme(sad.Add(-3*time.Hour))))
	if err != nil {
		t.Fatal(err)
	}
	puc.listaPuc = true
	if _, err := pozoviRucna[UpisRucnihJa](t, s, k, `{"proposal":"`+p.Proposal+`","confirm":true}`); err == nil {
		t.Error("upis bez čitanja postojećih")
	}
	if _, err := pozoviRucna[PrijedlogRucnihJa](t, s, k, fmt.Sprintf(`{"station":"p-ravnica","readings":[{"at":%q,"cm":103}]}`,
		uVrijeme(sad))); err == nil {
		t.Error("prijedlog bez čitanja postojećih")
	}
	var nista *UpisRucnihJa
	if nista.Trag() != "" {
		t.Error("prazan upis ima trag")
	}
	if promatrac("", Korisnik{}) != "" {
		t.Error("promatrač bez korisnika")
	}
}
