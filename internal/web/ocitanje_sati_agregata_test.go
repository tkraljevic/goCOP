package web

import (
	"context"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"gocop/internal/models"
)

// crpnaSPetCrpki upiše u registar crpnu stanicu s pet crpki
func (o *okolinaIzmjeneOcitanja) crpnaSPetCrpki(t *testing.T) *models.Structure {
	t.Helper()
	cs := &models.Structure{ID: uuid.New(), Name: "CS Primjer", Kind: models.StructureKindPumpingStation,
		SectorID: "P", AreaID: 1, CapacityText: "3x1 + 2x2"}
	if err := o.h.structureService.Create(context.Background(), o.ovl, cs); err != nil {
		t.Fatal(err)
	}
	return cs
}

// stranica iscrta stranicu rukovatelja; id je dio putanje, ako ga ima
func (o *okolinaIzmjeneOcitanja) stranica(t *testing.T, h http.HandlerFunc, adresa, id string) string {
	t.Helper()
	r := httptest.NewRequest(http.MethodGet, adresa, nil)
	r.SetPathValue("id", id)
	c := context.WithValue(r.Context(), contextKeyUser, o.admin)
	w := httptest.NewRecorder()
	h(w, r.WithContext(context.WithValue(c, contextKeyPerms, o.ovl)))
	if w.Code != http.StatusOK {
		t.Fatalf("%s: %d %s", adresa, w.Code, w.Body.String())
	}
	return w.Body.String()
}

// spremi pošalje izmjenu očitanja i vrati sate koji su nakon nje upisani
func (o *okolinaIzmjeneOcitanja) spremi(t *testing.T, id uuid.UUID, forma url.Values) string {
	t.Helper()
	w := posaljiObrazac(o.h.HandleUpdate, o.admin, o.ovl, "/readings/update", forma)
	if _, upit := preusmjerenje(t, w); upit.Get("error") != "" {
		t.Fatalf("izmjena nije prošla: %s", upit.Get("error"))
	}
	return o.procitaj(t, id).OpisSatiAgregata()
}

// Sati četvrtog i petog agregata od obrasca do povijesti: krivi upis vraća u
// obrazac i njih, upisani se vide u povijesti, otvoren pa poslan obrazac ih ne
// mijenja, neposlano polje ostaje kakvo je bilo, a poslano prazno se briše.
func TestObrazacUpisujeSateSvihAgregata(t *testing.T) {
	o := novaOkolinaIzmjeneOcitanja(t)
	cs := o.crpnaSPetCrpki(t)
	jucer := time.Now().In(models.Zagreb).AddDate(0, 0, -1).Format("2006-01-02T15:04")
	forma := url.Values{"structure_id": {cs.ID.String()}, "measured_at": {jucer},
		"structure_state": {models.StructureStateIdle}, "temp_c": {"x"}, "ag_hours_1": {"12"}, "ag_hours_5": {"7"}}

	// krivo upisana temperatura: obrazac se vrati s porukom i sa satima
	w := posaljiObrazac(o.h.HandleCreate, o.admin, o.ovl, "/readings/create", forma)
	if _, upit := preusmjerenje(t, w); upit.Get("error") == "" || upit.Get("ag_hours_5") != "7" {
		t.Fatalf("vraćeni obrazac nema upisane sate: %v", upit)
	}

	forma.Set("temp_c", "")
	w = posaljiObrazac(o.h.HandleCreate, o.admin, o.ovl, "/readings/create", forma)
	if _, upit := preusmjerenje(t, w); upit.Get("success") == "" {
		t.Fatalf("upis nije prošao: %v", upit)
	}
	rd, err := o.h.readingService.Get(context.Background(), o.zadnjeOcitanje(t))
	if err != nil {
		t.Fatal(err)
	}
	if got := rd.OpisSatiAgregata(); got != "12/—/—/—/7" {
		t.Fatalf("upisano %q", got)
	}
	povijest := o.stranica(t, o.h.ShowHistory, "/readings/structure/"+cs.ID.String(), cs.ID.String())
	if !strings.Contains(povijest, "12/—/—/—/7") {
		t.Error("povijest očitanja ne pokazuje sate petog agregata")
	}

	// otvoren pa poslan bez izmjena
	id := rd.ID.String()
	obrazac := poljaObrasca(t, o.stranica(t, o.h.ShowForm, "/readings/edit/"+id, id), "/readings/update")
	if !obrazac.Has("ag_hours_5") || obrazac.Has("ag_hours_6") {
		t.Errorf("obrazac stanice s pet crpki: %v", obrazac)
	}
	if got := o.spremi(t, rd.ID, obrazac); got != "12/—/—/—/7" {
		t.Errorf("obrazac poslan bez izmjena promijenio je sate u %q", got)
	}
	// dodan četvrti; peti nije poslan, a prvi je poslan prazan
	obrazac.Set("ag_hours_4", "0")
	obrazac.Set("ag_hours_1", "")
	obrazac.Del("ag_hours_5")
	if got := o.spremi(t, rd.ID, obrazac); got != "—/—/—/0/7" {
		t.Errorf("dodan četvrti: %q", got)
	}
	// peti poslan prazan
	obrazac.Set("ag_hours_5", "")
	if got := o.spremi(t, rd.ID, obrazac); got != "—/—/—/0" {
		t.Errorf("obrisan peti: %q", got)
	}
}

// zadnjeOcitanje je oznaka zadnjeg upisanog očitanja
func (o *okolinaIzmjeneOcitanja) zadnjeOcitanje(t *testing.T) uuid.UUID {
	t.Helper()
	var id string
	if err := o.baza.QueryRow(`SELECT id FROM readings ORDER BY created_at DESC LIMIT 1`).Scan(&id); err != nil {
		t.Fatal(err)
	}
	return uuid.MustParse(id)
}

// Novije računalo može imati sate i za više agregata nego što ih ovaj program
// upisuje. Obrazac ih ne pokazuje, ali ih izmjena ne briše.
func TestObrazacCuvaSatePrekoGranice(t *testing.T) {
	o := novaOkolinaIzmjeneOcitanja(t)
	cs := o.crpnaSPetCrpki(t)
	sati := make([]*int, models.NajviseAgregata+1)
	sati[0], sati[models.NajviseAgregata] = new(3), new(9)
	rd := &models.Reading{StructureID: cs.ID.String(), MeasuredAt: time.Date(2026, 11, 22, 6, 0, 0, 0, time.UTC),
		StructureState: models.StructureStateIdle, Source: models.ReadingSourceManual}
	rd.PostaviSateAgregata(sati)
	if err := o.ocit.Create(context.Background(), o.ovl, rd); err != nil {
		t.Fatal(err)
	}
	id := rd.ID.String()
	obrazac := poljaObrasca(t, o.stranica(t, o.h.ShowForm, "/readings/edit/"+id, id), "/readings/update")
	if zadnji := poljeSati(models.NajviseAgregata); !obrazac.Has(zadnji) || obrazac.Has(poljeSati(models.NajviseAgregata+1)) {
		t.Errorf("obrazac ne nudi točno %d agregata: %v", models.NajviseAgregata, obrazac)
	}
	obrazac.Set("ag_hours_1", "4")
	if got := o.spremi(t, rd.ID, obrazac); got != "4"+strings.Repeat("/—", models.NajviseAgregata-1)+"/"+strconv.Itoa(9) {
		t.Errorf("poslije izmjene: %q", got)
	}
}
