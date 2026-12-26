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
