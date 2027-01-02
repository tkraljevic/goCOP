package peers

import (
	"testing"
	"time"
)

// TestOdbijenoDanPoZoniDnevnika provjerava da se odbijena veza malo poslije
// ponoći po našem satu broji u novi dan (ne u prethodni UTC dan), dok zadnje
// vrijeme ostaje u UTC-u.
func TestOdbijenoDanPoZoniDnevnika(t *testing.T) {
	zagreb, err := time.LoadLocation("Europe/Zagreb")
	if err != nil {
		t.Fatal(err)
	}
	s := rubniCvor(t, "cop-proba")
	s.PostaviZonuDnevnika(zagreb)

	// 22:30 UTC ljeti = 00:30 idućeg dana u Zagrebu (2026-07-16)
	poslijePonoci := time.Date(2026, 7, 15, 22, 30, 0, 0, time.UTC)

	// Redak star točno 31 dan po zagrebačkom danu (2026-06-15) mora biti
	// obrisan pri čišćenju 2026-07-16 00:30, a ne 2026-07-15 (UTC).
	if _, err := s.db.Exec(`INSERT INTO razmjena_odbijeno (dan, vrsta, put, razlog, racunalo, broj, zadnje)
		VALUES ('2026-06-15', 'vrata', 'port', 'zauzeto', 'stari', 1, ?)`, poslijePonoci.AddDate(0, 0, -31)); err != nil {
		t.Fatal(err)
	}
	s.ocistiOdbijeno(ctxRub, poslijePonoci)
	var ostalo int
	if err := s.db.QueryRow(`SELECT COUNT(*) FROM razmjena_odbijeno WHERE racunalo = 'stari'`).Scan(&ostalo); err != nil {
		t.Fatal(err)
	}
	if ostalo != 0 {
		t.Fatalf("ocistiOdbijeno u 00:30 po našem satu nije obrisalo redak iz 2026-06-15 (ostalo %d)", ostalo)
	}

	// Odbijanje malo poslije ponoći broji se u 2026-07-16, a zadnje ostaje u UTC-u.
	s.zabiljeziOdbijenoU(ctxRub, poslijePonoci, VrstaDjelomicno, PutVrataPort, RazlogOznaka+" nova", "laptop-a", 1)
	zapisi, err := s.odbijenoU(ctxRub, poslijePonoci, 1)
	if err != nil {
		t.Fatal(err)
	}
	if len(zapisi) != 1 || zapisi[0].Dan != "2026-07-16" {
		t.Fatalf("odbijenoU(1) = %+v, očekivan jedan redak s dan='2026-07-16'", zapisi)
	}
	if !zapisi[0].Zadnje.Equal(poslijePonoci) {
		t.Fatalf("zadnje = %v, očekivano UTC %v", zapisi[0].Zadnje, poslijePonoci)
	}
	oznake, err := s.zapisaneOznakeU(ctxRub, "laptop-a", poslijePonoci)
	if err != nil || !oznake[RazlogOznaka+" nova"] {
		t.Fatalf("zapisaneOznakeU = %v, err=%v", oznake, err)
	}
}
