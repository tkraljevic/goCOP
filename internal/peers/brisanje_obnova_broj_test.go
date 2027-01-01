package peers

import (
	"context"
	"database/sql"
	"testing"

	"gocop/internal/ledger"
)

// Provjerava rubne grane i greške usklađivanja brojeva obnove: entitet izvan
// koraka tablica se preskače, a kvar tablice ili otkazan kontekst uredno
// vraća grešku kroz planUskladeObnove i brisanjeUBazi.
func TestPlanUskladeObnoveGreskeIRubovi(t *testing.T) {
	s := rubniCvor(t, "laptop-baranja")
	kanal := "prijave/16/2026"
	ured := ledger.New(s.db, "cop-osijek-ured")
	if _, err := s.rec.RecordIn(ctxRub, s.db, kanal, "nepoznat_entitet", "n-1", map[string]string{"id": "n-1"}); err != nil {
		t.Fatal(err)
	}
	if _, err := ured.RecordIn(ctxRub, s.db, kanal, "nepoznat_entitet", "n-1", map[string]string{"id": "n-1"}); err != nil {
		t.Fatal(err)
	}
	if _, err := s.rec.RecordIn(ctxRub, s.db, kanal, "nema_tablice", "x-1", map[string]string{"id": "x-1"}); err != nil {
		t.Fatal(err)
	}
	if _, err := ured.RecordIn(ctxRub, s.db, kanal, "nema_tablice", "x-1", map[string]string{"id": "x-1"}); err != nil {
		t.Fatal(err)
	}

	// Korak s nepostojećom tablicom javlja grešku kroz planUskladeObnove i brisanjeUBazi,
	// dok se nepoznat_entitet u v.obnova preskače bez greške.
	if err := s.PrijaviBrisanje(PrijavaBrisanja{
		Za: func(string) (KoraciKanala, bool) {
			return KoraciKanala{Koraci: []KorakBrisanja{{Tablica: "nema_tablice", UKanalu: "1", Ostaje: "1"}}}, true
		},
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := s.PregledBrisanja(ctxRub, kanal); err == nil {
		t.Error("nepostojeća tablica u planUskladeObnove mora vratiti grešku")
	}

	// Otkazan kontekst ruši kojaOstaje unutar uskladaZaZapis.
	tx := uTx(t, s)
	otkazan, otkazi := context.WithCancel(ctxRub)
	otkazi()
	u := uKanaluU(s, kanal, false)
	k := KorakBrisanja{Tablica: "nema_tablice", UKanalu: "1", Ostaje: "1"}
	v := vlastitoKanala{spomenici: map[zapisKnjige]bool{}, djelomicni: map[zapisKnjige]bool{}, vracaSeZapisi: map[zapisKnjige]bool{}}
	if _, _, err := s.uskladaZaZapis(otkazan, tx, k, []any{sql.Named("kanal", kanal), sql.Named("cvor", s.rec.Cvor())}, u.uGranicama, &v, zapisKnjige{"nema_tablice", "x-1"}); err == nil {
		t.Error("uskladaZaZapis s otkazanim kontekstom mora vratiti grešku")
	}
}
