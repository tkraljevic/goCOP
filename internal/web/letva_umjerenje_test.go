package web

import (
	"context"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"gocop/internal/models"
)

// Umjerenje mjernog uređaja (Odluke (23. 11. 2026.)): obrazac kartice ga nosi,
// zahtjev bez polja ga ne dira, a stranica letve kaže da se uređaj preračunava.
// Brojevi su izmišljeni.
func TestUmjerenjeIzObrascaLetve(t *testing.T) {
	forma := url.Values{"umjerenje_odsjecak": {"120,5"}, "umjerenje_nagib": {"0,85"}}
	f := stationForm{Obrazac: obrazacKartica,
		UmjerenjeOdsjecak: poljeObrasca(forma, "umjerenje_odsjecak"), UmjerenjeNagib: poljeObrasca(forma, "umjerenje_nagib")}
	var st models.Station
	f.primijeni(&st)
	if !st.ImaUmjerenje() || *st.UmjerenjeOdsjecak != 120.5 || *st.UmjerenjeNagib != 0.85 {
		t.Fatalf("kartica prenosi umjerenje: %v %v", st.UmjerenjeOdsjecak, st.UmjerenjeNagib)
	}
	stationForm{Obrazac: obrazacKartica, Name: "Jezero"}.primijeni(&st)
	if !st.ImaUmjerenje() {
		t.Error("zahtjev bez polja umjerenja ga je obrisao")
	}
	prazno := ""
	stationForm{Obrazac: obrazacKartica, UmjerenjeOdsjecak: &prazno, UmjerenjeNagib: &prazno}.primijeni(&st)
	if st.UmjerenjeOdsjecak != nil || st.UmjerenjeNagib != nil {
		t.Errorf("prazna polja trebaju obrisati umjerenje: %v %v", st.UmjerenjeOdsjecak, st.UmjerenjeNagib)
	}
	if poljeObrasca(url.Values{}, "umjerenje_nagib") != nil {
		t.Error("obrazac bez polja")
	}

	if umjerenjeLetve(&st) != nil {
		t.Error("okvir bez umjerenja")
	}
	ods, nag := 120.5, 0.85
	st.UmjerenjeOdsjecak, st.UmjerenjeNagib = &ods, &nag
	o := umjerenjeLetve(&st)
	if o == nil || !o.Teren || !strings.Contains(o.Tekst, "120,5 + 0,8500 · letva") {
		t.Errorf("okvir umjerenja: %+v", o)
	}
}

// Uz očitanje letve s umjerenjem stranica kaže da je broj s uređaja
// preračunat, a ne da je ispravljen po ručnom očitanju; popis očitanja takvoj
// letvi ne stavlja znak za teren. Letva i brojke su izmišljene.
func TestOcitanjeUzUmjerenjeNaStranici(t *testing.T) {
	p := novaPostavaKvara(t, kvaroviZadani{})
	p.donji.UmjerenjeOdsjecak, p.donji.UmjerenjeNagib = new(220.0), new(1.0)
	if err := p.stanice.UpdateStation(context.Background(), p.donji); err != nil {
		t.Fatal(err)
	}
	if _, err := p.ocitanja.ImportBatch(context.Background(), []models.Reading{{ID: uuid.New(), StationID: p.donji.ID.String(),
		MeasuredAt: time.Now().Add(-10 * time.Minute).Truncate(time.Minute), LevelCm: new(180), SirovoCm: new(400),
		Source: models.ReadingSourceImport, Origin: "primjer.test"}}); err != nil {
		t.Fatal(err)
	}
	html := zoviKao(t, p.mux, "/readings/station/"+p.donji.ID.String())
	if n := strings.Count(html, "uređaj 400 cm, preračunato po umjerenju"); n != 2 || strings.Contains(html, "po ručnom očitanju") {
		t.Errorf("stranica letve: %d puta preračunato, želim uz zadnje i u popisu, bez ispravka po ručnom", n)
	}
	if popis := zoviKao(t, p.mux, "/readings"); strings.Contains(popis, "data-znak-terena") {
		t.Error("umjerena letva ima znak za teren")
	}
}

// Okvir o umjerenju ne skriva okvir koji traži ručno očitanje ili provjeru:
// razlika veća od 150 cm, ispravak iza ispada, prevelik ili dugo
// nepotvrđen. Običan ispravak koji vrijedi uz umjerenje se ne ponavlja.
func TestOkvirUmjerenjaNeSkrivaCekanje(t *testing.T) {
	sad := time.Now()
	ods, nag := 10.0, 1.25
	st := &models.Station{UmjerenjeOdsjecak: &ods, UmjerenjeNagib: &nag}
	for _, x := range []struct {
		ime    string
		s      models.StanjeIspravka
		naslov string // prazno: samo okvir o umjerenju
	}{
		{"ništa", models.StanjeIspravka{}, ""},
		{"ispravak vrijedi", models.StanjeIspravka{PomakCm: 15, ImaRucno: true, RucnoKad: sad, RucnoCm: 315, SirovoCm: 300}, ""},
		{"razlika veća od 150", models.StanjeIspravka{ImaRucno: true, RucnoKad: sad, RucnoCm: 210, SirovoCm: 400}, "Ručno očitanje i mjerni uređaj jako se razlikuju."},
		{"čeka drugo ručno", models.StanjeIspravka{ImaRucno: true, RucnoKad: sad, RucnoCm: 330, SirovoCm: 300}, "Ručno očitanje odstupa od mjernog uređaja."},
		{"iza ispada", models.StanjeIspravka{PomakCm: 15, ImaRucno: true, RucnoKad: sad.Add(-50 * time.Hour), RucnoCm: 315, SirovoCm: 300,
			IspadOd: sad.Add(-49 * time.Hour), IspadDo: sad, CekaOd: sad}, "Mjerni uređaj treba ispraviti na terenu."},
		{"prevelik ispravak", models.StanjeIspravka{PomakCm: 180}, "Mjerni uređaj je vjerojatno u kvaru."},
		{"ručno predugo staro", models.StanjeIspravka{ImaRucno: true, RucnoKad: sad.AddDate(0, 0, -20), RucnoCm: 330, SirovoCm: 300, RucnoStaro: true}, "Ručno očitanje odstupa od mjernog uređaja."},
	} {
		var data ReadingHistoryData
		data.okviriIspravka(x.s, st)
		naslov := ""
		if data.Ispravak != nil {
			naslov = data.Ispravak.Naslov
		}
		if naslov != x.naslov || data.OkvirUmjerenja == nil || !data.Umjerenje.Ima() {
			t.Errorf("%s: ispravak %q, želim %q; umjerenje %+v", x.ime, naslov, x.naslov, data.OkvirUmjerenja)
		}
	}
	var bez ReadingHistoryData
	bez.okviriIspravka(models.StanjeIspravka{PomakCm: 15}, &models.Station{})
	if bez.Ispravak == nil || bez.OkvirUmjerenja != nil || bez.Umjerenje.Ima() {
		t.Errorf("letva bez umjerenja: %+v, %+v", bez.Ispravak, bez.OkvirUmjerenja)
	}
}

// Umjereni uređaj pokazuje 190 cm više od ručnog očitanja: stranica letve
// ima i okvir o razlici i okvir o umjerenju. Letva i brojke su izmišljene.
func TestStranicaUmjereneLetveSVelikomRazlikom(t *testing.T) {
	p := novaPostavaKvara(t, kvaroviZadani{})
	p.donji.UmjerenjeOdsjecak, p.donji.UmjerenjeNagib = new(10.0), new(1.25)
	if err := p.stanice.UpdateStation(context.Background(), p.donji); err != nil {
		t.Fatal(err)
	}
	sat := time.Now().Truncate(time.Hour)
	uredjaj := func(kad time.Time) models.Reading {
		return models.Reading{ID: uuid.New(), StationID: p.donji.ID.String(), MeasuredAt: kad, LevelCm: new(400), SirovoCm: new(510),
			Source: models.ReadingSourceImport, Origin: "primjer.test"}
	}
	if _, err := p.ocitanja.ImportBatch(context.Background(), []models.Reading{uredjaj(sat.Add(-5 * time.Hour)), uredjaj(sat.Add(-3 * time.Hour)),
		{ID: uuid.New(), StationID: p.donji.ID.String(), MeasuredAt: sat.Add(-4 * time.Hour), LevelCm: new(210), Source: models.ReadingSourceManual, Observer: "Ivo Ivić"},
	}); err != nil {
		t.Fatal(err)
	}
	html := zoviKao(t, p.mux, "/readings/station/"+p.donji.ID.String())
	for _, dio := range []string{"data-ispravak-telemetrije", "Ručno očitanje i mjerni uređaj jako se razlikuju.", "je 210 cm, a uređaj je tada pokazivao 400 cm",
		"data-okvir-umjerenja", "Mjerni uređaj treba umjeriti na terenu."} {
		if !strings.Contains(html, dio) {
			t.Errorf("na stranici letve nema %q", dio)
		}
	}
}
