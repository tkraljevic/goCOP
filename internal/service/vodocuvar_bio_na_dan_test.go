package service

import (
	"testing"
	"time"

	"github.com/google/uuid"

	"gocop/internal/models"
)

// Bez povijesti zaduženja, ili kad se ona ne da pročitati, osoba se ne
// smatra vodočuvarom na dan lista, pa joj se stari nacrt ne otvara.
func TestBioVodocuvarNaDanBezPovijesti(t *testing.T) {
	dan := time.Date(2026, 3, 10, 0, 0, 0, 0, models.Zagreb)
	if (&VodocuvarService{}).bioVodocuvarNaDan(&models.User{ID: uuid.New()}, dan) {
		t.Error("bez izvora povijesti osoba je proglašena vodočuvarom")
	}

	o := novaOkolinaVodocuvara(t)
	pero, _ := o.vdVodocuvarUBazi(t)
	if !o.vs.bioVodocuvarNaDan(pero, time.Now().In(models.Zagreb)) {
		t.Fatal("vodočuvar s važećim zaduženjem nije prepoznat")
	}
	if err := o.baza.Close(); err != nil {
		t.Fatal(err)
	}
	if o.vs.bioVodocuvarNaDan(pero, time.Now().In(models.Zagreb)) {
		t.Error("uz grešku čitanja povijesti osoba je proglašena vodočuvarom")
	}
}
