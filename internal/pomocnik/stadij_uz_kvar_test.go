package pomocnik

import (
	"context"
	"encoding/json"
	"testing"
	"time"

	"gocop/internal/models"
	"gocop/internal/plato"
	"gocop/internal/service"
)

// Alati uz kvar mjernog uređaja (stadij_uz_kvar.go). Ravnica ima pragove
// 300, 400 i 500 cm, a zadnje joj je očitanje uređaja 410 cm prije 3 sata.
// Letve i brojevi su izmišljeni.

// lazniStadij je zadano stanje kvara letve i zadnje dobro očitanje.
type lazniStadij struct {
	k      service.KvarLetve
	bez    string
	dobro  *models.Reading
	greska error
}

func (l lazniStadij) Trenutno(context.Context, *models.Station, time.Time) service.KvarLetve {
	return l.k
}
func (l lazniStadij) BezProvjere(context.Context, string) string { return l.bez }
func (l lazniStadij) ZadnjeDobro(context.Context, string, service.KvarLetve) (*models.Reading, error) {
	return l.dobro, l.greska
}

// prepoznatKvar su mjerila koja u svakom razdoblju nađu isti kvar.
type prepoznatKvar struct{ od time.Time }

func (prepoznatKvar) Stanje(context.Context, string) (*plato.Kvar, error) { return nil, nil }
func (p prepoznatKvar) KvaroviRazdoblja(context.Context, string, time.Time, time.Time) ([]plato.Kvar, error) {
	return []plato.Kvar{{Vrsta: plato.Zaglavljen, Od: p.od, Do: sadOcitanja}}, nil
}
func (prepoznatKvar) Izuzeta(context.Context, string) bool { return false }

var (
	odKvara = sadOcitanja.Add(-5 * time.Hour)
	// pod ručnom oznakom (A), prepoznat kvar (B) i kvar koji se ne da
	// provjeriti (C)
	kvarA = service.KvarIz([]models.KvarUredjaja{{Letva: "p-ravnica", Od: odKvara}}, false, service.UredjajLetve{})
	kvarB = service.NovaProvjeraKvara(prepoznatKvar{od: odKvara}, nil, nil).Trenutno(context.Background(), &models.Station{Code: "p-ravnica"}, odKvara)
	kvarC = service.KvarIz(nil, true, service.UredjajLetve{})
)

func dobroOcitanje(prije time.Duration, cm int, izvor string) *models.Reading {
	return &models.Reading{MeasuredAt: sadOcitanja.Add(-prije), LevelCm: &cm, Source: izvor, Origin: "hdv.voda.hr"}
}

// okolinaUzKvar je okolina u kojoj Ravnici zadnje očitanje daje uređaj.
func okolinaUzKvar(t *testing.T) *okolinaOcitanja {
	t.Helper()
	o := novaOkolinaOcitanja(t)
	if _, err := o.baza.Exec(`DELETE FROM readings WHERE id = ?`, o.rucno.ID.String()); err != nil {
		t.Fatal(err)
	}
	return o
}

func ravnicaIz(t *testing.T, iz IzvoriOcitanja) LetvaJa {
	t.Helper()
	v, err := iz.getStation(context.Background(), korisnik("preglednik", false, preglednikSektora()), json.RawMessage(`{"station":"p-ravnica"}`))
	if err != nil {
		t.Fatal(err)
	}
	return v.(LetvaJa)
}

// provjeriPrag provjerava prag, stanje, razlog i vodostaj očitanja iz kojeg
// je prag (0: nema ga).
func provjeriPrag(t *testing.T, gdje, prag string, s StadijUzKvarJa, wantPrag, status, razlog string, od int) {
	t.Helper()
	if prag != wantPrag || s.ThresholdStatus != status || s.ThresholdNote != razlog || (s.ThresholdFromCm != nil) != (od != 0) ||
		(s.ThresholdFrom != nil) != (od != 0) || (od != 0 && *s.ThresholdFromCm != od) {
		t.Errorf("%s: prag %q, %+v; treba %q, %q, %q, od %d", gdje, prag, s, wantPrag, status, razlog, od)
	}
}

// get_station: vodostaj, pragovi i razlog za svaki slučaj kvara, kao vrh
// stranice letve.
func TestGetStationUzKvar(t *testing.T) {
	const pripremno, redovna, izvanredna = "prag pripremnog stanja", "prag redovne obrane", "prag izvanredne obrane"
	uKvaru, vjerojatno := service.RazlogKvaraOperatera, service.RazlogVjerojatnogKvara
	for _, s := range []struct {
		ime          string
		stadij       lazniStadij
		vodostaj     int // latest; 0 kad ga nema
		prag, status string
		razlog       string
		od           int
	}{
		{"A", lazniStadij{k: kvarA, dobro: dobroOcitanje(8*time.Hour, 310, models.ReadingSourceManual)}, 310, pripremno, PragIzDobrog, uKvaru, 310},
		{"A bez dobrog", lazniStadij{k: kvarA}, 0, "", PragNepoznat, napomenaBezDobrog, 0},
		{"A, dobro se ne da pročitati", lazniStadij{k: kvarA, greska: errIzmisljena}, 0, "", PragNeprovjeren, uKvaru + uzNeprovjereno, 0},
		{"B, dobro više", lazniStadij{k: kvarB, dobro: dobroOcitanje(8*time.Hour, 510, models.ReadingSourceManual)}, 410, izvanredna, PragNepotvrden, vjerojatno, 510},
		{"B, isti stadij", lazniStadij{k: kvarB, dobro: dobroOcitanje(8*time.Hour, 430, models.ReadingSourceManual)}, 410, redovna, PragNepotvrden, vjerojatno, 0},
		{"B bez dobrog", lazniStadij{k: kvarB}, 410, redovna, PragNepotvrden, vjerojatno, 0},
		{"B, dobro se ne da pročitati", lazniStadij{k: kvarB, greska: errIzmisljena}, 410, redovna, PragNepotvrden, vjerojatno, 0},
		{"C", lazniStadij{k: kvarC}, 410, redovna, PragNeprovjeren, service.RazlogProvjeraNeRadi, 0},
		{"izuzeta letva", lazniStadij{bez: service.RazlogIzuzeteLetve}, 410, redovna, PragNeprovjeren, service.RazlogIzuzeteLetve, 0},
		{"bez kvara", lazniStadij{}, 410, redovna, "", "", 0},
	} {
		t.Run(s.ime, func(t *testing.T) {
			iz := okolinaUzKvar(t).izvori(lazniKvarovi{})
			iz.Stadij = s.stadij
			l := ravnicaIz(t, iz)
			provjeriPrag(t, "vs_thresholds", l.VsThresholds.Reached, l.VsThresholds.StadijUzKvarJa, s.prag, s.status, s.razlog, s.od)
			if (l.Latest != nil) != (s.vodostaj != 0) || (l.Latest != nil && (l.Latest.LevelCm == nil || *l.Latest.LevelCm != s.vodostaj)) {
				t.Fatalf("latest: %+v; treba %d cm", l.Latest, s.vodostaj)
			}
			if s.ime == "A" && (l.Latest.Trend != "" || l.Latest.Change24hUnknown != "" || l.Latest.FlowM3s != nil || l.Latest.AgeHours != 8 || l.Latest.Source != IzvorRucno) {
				t.Errorf("A ima tijek ili protok uređaja: %+v", l.Latest)
			}
			if s.ime == "bez kvara" && l.Latest.Trend == "" {
				t.Error("bez kvara letva ima trend")
			}
		})
	}
}

// Uređaj u B javlja vodostaj ispod praga, a zadnje dobro se ne da
// pročitati: ne zna se je li prag dosegnut. „Nije provjereno” se ne piše uz
// očitanje starije od 14 dana, a letva bez očitanja kaže da ga nema.
func TestGetStationUzKvarRubovi(t *testing.T) {
	o := okolinaUzKvar(t)
	if _, err := o.baza.Exec(`UPDATE readings SET level_cm = 120 WHERE id = ?`, o.telemetrija.ID.String()); err != nil {
		t.Fatal(err)
	}
	iz := o.izvori(lazniKvarovi{})
	iz.Stadij = lazniStadij{k: kvarB, greska: errIzmisljena}
	l := ravnicaIz(t, iz)
	provjeriPrag(t, "B ispod praga", l.VsThresholds.Reached, l.VsThresholds.StadijUzKvarJa, "", PragNeprovjeren, service.RazlogVjerojatnogKvara+uzNeprovjereno, 0)

	iz = okolinaUzKvar(t).izvori(lazniKvarovi{})
	iz.Stadij = lazniStadij{k: kvarC}
	for dana, status := range map[int]string{13: PragNeprovjeren, 15: ""} {
		iz.Sat = func() time.Time { return sadOcitanja.AddDate(0, 0, dana) }
		if l := ravnicaIz(t, iz); l.VsThresholds.Reached != "prag redovne obrane" || l.VsThresholds.ThresholdStatus != status {
			t.Errorf("očitanje staro %d dana: %+v; treba status %q", dana, l.VsThresholds, status)
		}
	}

	if s := iz.stanjeSada(context.Background(), *o.tiho, nil); s.rd != nil || s.pragovi.Note == "" || s.pragovi.ThresholdStatus != "" {
		t.Errorf("letva bez očitanja: %+v", s)
	}
}

// get_station uzima zadnji vodostaj i kad je poslije njega više od 20 upisa
// samo s temperaturom vode.
func TestGetStationPrekoUpisaBezVodostaja(t *testing.T) {
	o := okolinaUzKvar(t)
	for i := range 25 {
		if err := o.dodajTemperaturu(sadOcitanja.Add(-time.Duration(100-i) * time.Minute)); err != nil {
			t.Fatal(err)
		}
	}
	if l := ravnicaIz(t, o.izvori(lazniKvarovi{})); l.Latest == nil || l.Latest.LevelCm == nil || *l.Latest.LevelCm != 410 || l.VsThresholds.Reached != "prag redovne obrane" {
		t.Errorf("latest %+v, vs_thresholds %+v", l.Latest, l.VsThresholds)
	}
	greska := o.izvori(lazniKvarovi{})
	greska.Ocitanja = laznaOcitanja{popis: errIzmisljena}
	if err := greska.sadaIKrajnosti(context.Background(), *o.ravnica, &LetvaJa{}); err == nil {
		t.Error("zadnji vodostaj se ne da pročitati, a alat to ne javlja")
	}
}

// get_latest_readings: isto na popisu svih letava i uz threshold, gdje
// letva u kvaru ide izvan poretka s razlogom i pragom.
func TestGetLatestReadingsUzKvar(t *testing.T) {
	const pripremno, redovna, izvanredna = "prag pripremnog stanja", "prag redovne obrane", "prag izvanredne obrane"
	uKvaru, vjerojatno := service.RazlogKvaraOperatera, service.RazlogVjerojatnogKvara
	dobro := dobroOcitanje(8*time.Hour, 310, models.ReadingSourceManual)
	for _, s := range []struct {
		ime          string
		kvar         *models.StadijUzKvar
		vodostaj     int // 0 kad ga nema
		prag, status string
		razlog       string
		od           int
		izvan        string // razlog izvan poretka; prazno: u poretku
	}{
		{"A", &models.StadijUzKvar{Oznacen: true, Razlog: uKvaru, Dobro: dobro, Faza: models.PhasePrep}, 310, pripremno, PragIzDobrog, uKvaru, 310, uKvaru},
		{"A, dobro neprovjereno", &models.StadijUzKvar{Oznacen: true, Neprovjereno: true, Razlog: uKvaru, Dobro: dobro, Faza: models.PhasePrep},
			310, pripremno, PragIzDobrog, uKvaru + uzNeprovjereno, 310, uKvaru},
		{"A bez dobrog", &models.StadijUzKvar{Oznacen: true, Razlog: uKvaru, Faza: models.PhaseUnknown}, 0, "", PragNepoznat, napomenaBezDobrog, 0, uKvaru},
		{"B iz dobrog", &models.StadijUzKvar{Razlog: vjerojatno, Dobro: dobroOcitanje(8*time.Hour, 510, models.ReadingSourceManual), Faza: models.PhaseEmergency},
			410, izvanredna, PragNepotvrden, vjerojatno, 510, vjerojatno},
		{"B iz zadnjeg", &models.StadijUzKvar{Razlog: vjerojatno, Faza: models.PhaseRegular}, 410, redovna, PragNepotvrden, vjerojatno, 0, vjerojatno},
		{"C", &models.StadijUzKvar{Neprovjereno: true, Razlog: service.RazlogProvjeraNeRadi, Faza: models.PhaseRegular}, 410, redovna, PragNeprovjeren, service.RazlogProvjeraNeRadi, 0, ""},
		{"stadij se ne zna", &models.StadijUzKvar{Neprovjereno: true, StadijNepoznat: true, Razlog: service.RazlogProvjeraNeRadi, Faza: models.PhaseNormal},
			410, "", PragNeprovjeren, service.RazlogProvjeraNeRadi, 0, ""},
		{"B, dobro se ne da pročitati", &models.StadijUzKvar{Neprovjereno: true, StadijNepoznat: true, Razlog: vjerojatno, Faza: models.PhaseNormal},
			410, "", PragNeprovjeren, vjerojatno + uzNeprovjereno, 0, vjerojatno},
		{"bez kvara, izuzeta", nil, 410, redovna, PragNeprovjeren, service.RazlogIzuzeteLetve, 0, ""},
	} {
		t.Run(s.ime, func(t *testing.T) {
			o := okolinaUzKvar(t)
			kvarovi := lazniKvarovi{}
			if s.izvan == vjerojatno {
				kvarovi.kvar = map[string]*plato.Kvar{"p-ravnica": {Vrsta: plato.Zaglavljen, Traje: true}}
			}
			iz := o.izvori(kvarovi)
			iz.Stadij = lazniStadij{bez: service.RazlogIzuzeteLetve}
			iz.UzKvar = func(_ context.Context, letve []models.GaugeSummary) []models.GaugeSummary {
				out := append([]models.GaugeSummary(nil), letve...)
				for i := range out {
					if out[i].StationID == o.ravnica.ID.String() {
						out[i].Kvar = s.kvar
					}
				}
				return out
			}
			svi := zadnjaIz(t, iz, `{}`)
			z := svi.Stations[indeksLetve(t, svi.Stations, "p-ravnica")]
			provjeriPrag(t, "popis", z.Threshold, z.StadijUzKvarJa, s.prag, s.status, s.razlog, s.od)
			if (z.LevelCm != nil) != (s.vodostaj != 0) || (z.LevelCm != nil && *z.LevelCm != s.vodostaj) {
				t.Errorf("vodostaj: %+v; treba %d", z, s.vodostaj)
			}
			if oznacen := s.kvar != nil && s.kvar.Oznacen; oznacen != (z.ChangeCm == nil) {
				t.Errorf("promjena uz oznaku %v: %v", oznacen, z.ChangeCm)
			}
			red := zadnjaIz(t, iz, `{"threshold":"regular"}`)
			if s.izvan == "" {
				if len(red.OutsideOrder) != 0 || len(red.Stations) != 1 || *red.Stations[0].VsThreshold.AboveCm != 10 {
					t.Errorf("letva treba biti u poretku: %+v", red)
				}
				return
			}
			if len(red.Stations) != 0 || len(red.OutsideOrder) != 1 || red.OutsideOrder[0].Reason != s.izvan || red.OutsideOrder[0].Threshold != s.prag {
				t.Errorf("izvan poretka %+v; treba razlog %q i prag %q", red.OutsideOrder, s.izvan, s.prag)
			}
		})
	}
}

func zadnjaIz(t *testing.T, iz IzvoriOcitanja, ulaz string) OdgovorZadnjih {
	t.Helper()
	v, err := iz.getLatestReadings(context.Background(), Korisnik{}, json.RawMessage(ulaz))
	if err != nil {
		t.Fatal(err)
	}
	return v.(OdgovorZadnjih)
}

func indeksLetve(t *testing.T, letve []ZadnjeJa, sifra string) int {
	t.Helper()
	for i, z := range letve {
		if z.Code == sifra {
			return i
		}
	}
	t.Fatalf("letve %s nema u odgovoru", sifra)
	return -1
}

// get_readings: vrijednost uređaja pod oznakom nema prag, nego samo razlog;
// upis bez vodostaja (samo temperatura vode) o uređaju ne govori ništa, pa
// ni razloga nema.
func TestGetReadingsUzKvar(t *testing.T) {
	o := okolinaUzKvar(t)
	if err := o.dodajTemperaturu(sadOcitanja.Add(-time.Hour)); err != nil {
		t.Fatal(err)
	}
	const redovna = "prag redovne obrane"
	for ime, s := range map[string]struct {
		k                    service.KvarLetve
		prag, status, razlog string
	}{
		"A": {kvarA, "", "", service.RazlogKvaraOperatera},
		"B": {kvarB, redovna, PragNepotvrden, service.RazlogVjerojatnogKvara},
		"C": {kvarC, redovna, PragNeprovjeren, service.RazlogProvjeraNeRadi},
	} {
		iz := o.izvori(lazniKvarovi{})
		iz.Stadij = lazniStadij{k: s.k}
		v, err := iz.getReadings(context.Background(), Korisnik{}, json.RawMessage(`{"station":"p-ravnica","days":1}`))
		if err != nil {
			t.Fatal(err)
		}
		r := v.(OdgovorOcitanja).Readings
		if len(r) != 2 || r[0].TempC == nil {
			t.Fatalf("%s: %+v", ime, r)
		}
		provjeriPrag(t, ime+", samo temperatura", r[0].Threshold, r[0].StadijUzKvarJa, "", "", "", 0)
		provjeriPrag(t, ime+", uređaj", r[1].Threshold, r[1].StadijUzKvarJa, s.prag, s.status, s.razlog, 0)
	}
}

// Stanje kvara čita se najmanje za zadnjih 14 dana, i kad se pita za kraće.
func TestKvarLetveZaProzor(t *testing.T) {
	iz := IzvoriOcitanja{Sat: func() time.Time { return sadOcitanja }}
	st := &models.Station{Code: "p-ravnica"}
	if k, bez := iz.kvarLetveZa(context.Background(), st, sadOcitanja); bez != service.RazlogRacunaloBezProvjere || k.Neprovjeren() {
		t.Errorf("bez provjere: %+v, %q", k, bez)
	}
	if r := iz.bezProvjereZa(context.Background(), st.Code); r != service.RazlogRacunaloBezProvjere {
		t.Errorf("bez provjere, popis: %q", r)
	}
	for ime, s := range map[string]struct{ od, want time.Time }{
		"kratko": {sadOcitanja.Add(-time.Hour), sadOcitanja.Add(-service.ProzorDobrog)},
		"dugo":   {sadOcitanja.AddDate(0, 0, -30), sadOcitanja.AddDate(0, 0, -30)},
	} {
		z := &zapisRazdoblja{}
		iz.Stadij = z
		iz.kvarLetveZa(context.Background(), st, s.od)
		if !z.od.Equal(s.want) {
			t.Errorf("%s: čitano od %v; treba %v", ime, z.od, s.want)
		}
	}
}

// zapisRazdoblja pamti od kada je stanje kvara traženo.
type zapisRazdoblja struct {
	lazniStadij
	od time.Time
}

func (z *zapisRazdoblja) Trenutno(_ context.Context, _ *models.Station, od time.Time) service.KvarLetve {
	z.od = od
	return service.KvarLetve{}
}
