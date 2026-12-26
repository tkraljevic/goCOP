package web

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"gocop/internal/models"
	"gocop/internal/service"
)

// Kad se nepredani dnevni listovi vodočuvara ne daju pročitati iz baze,
// kartica „Čeka tebe” rukovoditelja sektora, branjenog područja i uprave to
// jasno kaže umjesto da šuti i tvrdi da ništa ne čeka. Podaci su izmišljeni.
func TestNepredaniListoviNaNaslovnojRukovoditeljaUzKvar(t *testing.T) {
	o := novaOkolinaDnevnika(t)
	s := &Server{vodocuvar: o.vod}
	h := &DashboardHandler{izvori: IzvoriNaslovne{Nepredani: s.nepredaniUSektoru}}

	rukSektora := dozvoleUpraveSektora(models.RoleSectorLeader)
	rukBP := dozvoleRukovoditeljaBP(models.RoleAreaLeader)
	rukSektora.User.Duties[0].SectorID = nizNaslovne("P")
	rukSektora.AllowedSectors = map[string]bool{"P": true}
	rukBP.User.Duties[0].SectorID, rukBP.User.Duties[0].AreaID = nizNaslovne("P"), brojNaslovne(1)
	rukBP.AllowedAreas = map[int]bool{1: true}
	uprava := dozvoleNaslovne(false, models.RoleNationalLeader)

	sad := time.Date(2026, 10, 15, 10, 0, 0, 0, models.Zagreb)
	req := httptest.NewRequest(http.MethodGet, "/naslovna/kartica/za-rijesiti", nil)

	// Kad baza radi i nema nepredanih listova: „Ništa te ne čeka.”
	if k := h.zaRijesitiSektora(req, rukSektora, "P", sad); k.Prazno == nil || k.Prazno.Vrsta != PraznoGotovo || k.Prazno.Tekst != "Ništa te ne čeka." {
		t.Fatalf("sektor bez nepredanih: %+v", k.Prazno)
	}
	if k := h.zaRijesitiPodrucja(context.Background(), rukBP, rukBP.User.Duties[0], sad); k.Prazno == nil || k.Prazno.Vrsta != PraznoGotovo || k.Prazno.Tekst != "Ništa te ne čeka." {
		t.Fatalf("područje bez nepredanih: %+v", k.Prazno)
	}

	// Kvar čitanja dnevnih listova u bazi
	o.preimenuj(t, "vodocuvarski_listovi")

	const zeli = "Trenutačno se ne daju pročitati: nepredani dnevni listovi. Pokušaj ponovno."

	if k := h.zaRijesitiSektora(req, rukSektora, "P", sad); k.Prazno == nil || k.Prazno.Vrsta != PraznoNedostupno || k.Prazno.Tekst != zeli {
		t.Errorf("sektor uz kvar nepredanih: %+v", k.Prazno)
	}
	if k := h.zaRijesitiPodrucja(context.Background(), rukBP, rukBP.User.Duties[0], sad); k.Prazno == nil || k.Prazno.Vrsta != PraznoNedostupno || k.Prazno.Tekst != zeli {
		t.Errorf("područje uz kvar nepredanih: %+v", k.Prazno)
	}

	// Uprava s jednim sektorom u stanju: nepredani nepročitani uz pročitano stanje
	st := stavkeZaRijesiti{
		Stanja:    []service.StanjeObrane{{Sektor: "P", Stadij: models.PhasePrep}},
		Nepredani: map[string][]models.VodocuvarskiList{},
	}
	h.nepredaniPoSektorima(context.Background(), uprava, &st)
	kUprava := karticaZaRijesiti(st, sad)
	if kUprava.Broj != 1 || kUprava.Napomena != zeli {
		t.Errorf("uprava sa sektorskim izvješćem i kvarom nepredanih: broj=%d napomena=%q", kUprava.Broj, kUprava.Napomena)
	}

	// Uprava bez drugih stavki: PraznoNedostupno umjesto „Ništa te ne čeka.”
	stPrazno := stavkeZaRijesiti{
		Stanja:    []service.StanjeObrane{{Sektor: "P", Stadij: models.PhaseNormal}},
		Nepredani: map[string][]models.VodocuvarskiList{},
	}
	h.nepredaniPoSektorima(context.Background(), uprava, &stPrazno)
	kPrazno := karticaZaRijesiti(stPrazno, sad)
	if kPrazno.Prazno == nil || kPrazno.Prazno.Vrsta != PraznoNedostupno || kPrazno.Prazno.Tekst != zeli {
		t.Errorf("uprava bez drugih stavki uz kvar nepredanih: %+v", kPrazno.Prazno)
	}
}
