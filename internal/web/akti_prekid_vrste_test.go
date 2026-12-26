package web

import (
	"context"
	"net/http"
	"strings"
	"testing"
	"time"

	"gocop/internal/ledger"
	"gocop/internal/models"
	"gocop/internal/repository"
)

// Kroz obrazac /akti/novi: pokušaj jednog prekida za dionice pod obranom od
// poplava i pod obranom od leda vraća obrazac s porukom i popisom dionica po
// vrsti; osoba zatim na obrascu napravi dva zasebna prekida.
func TestObrazacPrekidZasebnoZaPoplavuILed(t *testing.T) {
	o := novaOkolinaObrasca(t)
	o.ovjeri(o.polja("USPOSTAVA", 10, "P.1.1"))
	ledPolja := o.polja("USPOSTAVA", 8, "P.1.2")
	ledPolja.Set("led", "1")
	o.ovjeri(ledPolja)

	l := o.posalji(o.polja("PREKID", 2, "P.1.1", "P.1.2")).Header().Get("Location")
	if !strings.HasPrefix(l, "/akti/novi?") {
		t.Fatalf("očekivan povratak na obrazac, dobiveno: %s", l)
	}
	provjeriSadrzi(t, "poruka odbijenog prekida", mustUnescape(l),
		"zaseban prekid", "poplava", "leda", "P.1.1", "P.1.2")

	for ime, dionica := range map[string]string{"poplava": "P.1.1", "led": "P.1.2"} {
		loc := o.posalji(o.polja("PREKID", 2, dionica)).Header().Get("Location")
		if !strings.HasPrefix(loc, "/akti/") || strings.HasPrefix(loc, "/akti/novi") {
			t.Fatalf("zaseban prekid (%s) nije sastavljen: %s", ime, loc)
		}
	}
}

// Već ovjeren stari mješoviti akt i dalje se otvara na stranici i ispisuje u PDF.
func TestStariOvjereniMjesovitiPrekidPDF(t *testing.T) {
	o := novaOkolinaObrasca(t)
	stari := &models.Akt{
		ID: "stari-mjesoviti-pdf", Sektor: "P", AreaID: 1,
		Radnja: models.AktPrekid, Stupanj: models.PhasePrep, Status: models.AktOvjeren,
		Broj: 99, Godina: 2025, StationID: o.letva.ID.String(), StationName: o.letva.Name,
		Watercourse: o.letva.Watercourse, OvjerioID: "pperic", Ovjerio: "Pero Perić",
		OvjeraKod: "KOD-99", Vrijedi: time.Now().Add(-3 * time.Hour),
		Dionice:    []models.AktDionica{{Code: "P.1.1", Opis: "rijeka Primjerica"}, {Code: "P.1.2", Opis: "kanal Probni"}},
		IzvanSnage: "Stavljaju se izvan snage Obavijest o uspostavi pripremnog stanja obrane od poplava i Obavijest o uspostavi pripremnog stanja obrane od leda.",
	}
	repo := repository.NewAktiRepository(o.baza, ledger.New(o.baza, "test"))
	if err := repo.SaveAkt(context.Background(), stari); err != nil {
		t.Fatal(err)
	}
	if pdf := PDFAkta(stari, models.Terms(), UstrojAkta{}); len(pdf) == 0 || !strings.HasPrefix(string(pdf), "%PDF-") {
		t.Fatalf("PDF starog ovjerenog akta nije nastao (%d B)", len(pdf))
	}
	if w := o.zovi(o.mux, "rukovoditelj", http.MethodGet, "/akti/"+stari.ID, nil); w.Code != http.StatusOK {
		t.Errorf("otvaranje starog ovjerenog akta: %d", w.Code)
	}
}
