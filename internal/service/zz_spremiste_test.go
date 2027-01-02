package service

import (
	"log"
	"os"
	"testing"
	"time"

	"gocop/internal/repository"
	"gocop/internal/sadrzaj"
)

// Ovjere i objave pišu PDF-ove u spremište sadržaja, pa ga i testovi paketa
// trebaju. Jedno memorijsko spremište za cijeli paket: sadržaj se vodi po
// otisku, pa se testovi međusobno ne gaze.
//
// Testovi rade kao računalo kojem je sat u UTC-u, da se vidi piše li program
// svejedno naše vrijeme. Zona se postavi jednom, prije svih testova: test koji
// bi je mijenjao usput sudarao bi se sa satovima ranijih testova.
func TestMain(m *testing.M) {
	time.Local = time.UTC
	sp, err := sadrzaj.Otvori("")
	if err != nil {
		log.Fatal(err)
	}
	repository.SetSpremiste(sp)
	kod := m.Run()
	sp.Zatvori()
	os.Exit(kod)
}
