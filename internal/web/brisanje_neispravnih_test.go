package web

import (
	"database/sql"
	"errors"
	"net/http"
	"net/http/httptest"
	"net/url"
	"testing"
	"time"

	"github.com/google/uuid"

	"gocop/internal/models"
	"gocop/internal/repository"
)

// Poruka kaže što je obrisano i obnovljeno, a provjeru traži samo za ono što
// stvarno nije obnovljeno. Vrsta zapisa stoji riječima.
func TestPorukaNakonBrisanja(t *testing.T) {
	for _, p := range []struct {
		opis, vrsta, poruka string
		n                   int
		o                   repository.ObnovaNakonBrisanja
		err                 error
	}{
		{"sve obnovljeno", "success", "Iz povijesti izmjena obrisane su 2 neispravne verzije. Zapisi su obnovljeni iz povijesti izmjena.", 2, repository.ObnovaNakonBrisanja{Obnovljeno: 1}, nil},
		{"ništa pogođeno", "success", "Iz povijesti izmjena obrisano je 0 neispravnih verzija.", 0, repository.ObnovaNakonBrisanja{}, nil},
		{"bez verzije", "success", "Iz povijesti izmjena obrisano je 5 neispravnih verzija. Zapisi su obnovljeni iz povijesti izmjena. Bez ijedne ispravne verzije u povijesti izmjena ostalo je 4 zapisa (Letve: 1, Očitanja: 2, ostalo: 1). " +
			"Program ih nije mijenjao, a drugim računalima ne idu dok ih netko ponovno ne spremi. Provjeri ih.", 5,
			repository.ObnovaNakonBrisanja{Obnovljeno: 1, BezVerzije: map[string]int{"stations": 1, "readings": 2, "nepoznato": 1}}, nil},
		{"dio nije prošao", "error", "Iz povijesti izmjena obrisane su 3 neispravne verzije. Promjena prava čeka potvrdu za 1 račun ili dužnost i dotad ne vrijedi. " +
			"2 zapisa nisu obnovljena. Program će pokušati ponovno uz sljedeću razmjenu, a dotad provjeri što se vidi.", 3, repository.ObnovaNakonBrisanja{Neuspjelo: 2, NaPotvrdi: 1}, nil},
		{"ostaci", "error", "Iz povijesti izmjena obrisana je 1 neispravna verzija. Zapisi su obnovljeni iz povijesti izmjena. Na ovom računalu možda je ostao zapis kojeg u povijesti izmjena više nema. Pokreni Obnovi zapise iz povijesti.", 1,
			repository.ObnovaNakonBrisanja{Obnovljeno: 1, Ostaci: true}, nil},
		{"greška", "error", "Obrisana je 1 neispravna verzija, ali zapisi nisu obnovljeni iz povijesti izmjena. Razlog je u dnevniku programa. Pokreni Obnovi zapise iz povijesti.", 1,
			repository.ObnovaNakonBrisanja{}, errors.New("baza je zauzeta")},
	} {
		if vrsta, poruka := porukaNakonBrisanja(p.n, p.o, p.err); vrsta != p.vrsta || poruka != p.poruka {
			t.Errorf("%s: %s %q", p.opis, vrsta, poruka)
		}
	}
}

// Očitanje s računala kojem je sat išao tri dana naprijed prekrilo je
// ispravak. Brisanje neispravnih zapisa vraća ispravak, kako stranica i kaže.
func TestBrisanjeNeispravnihVracaIspravakOcitanja(t *testing.T) {
	ps, rec, baza := cvorZaUvoz(t, "cop-primjer")
	h := &DBMaintHandler{db: func() *sql.DB { return baza }, rec: rec, peers: ps, dbPath: func() string { return "" }, tmpl: predlozakStranice(t, "baza.html")}
	letva := uuid.NewString()
	if _, err := baza.Exec(`INSERT INTO stations (id, code, name, created_at, updated_at) VALUES (?, 'vrbik', 'Vrbik', '2026-01-01', '2026-01-01')`, letva); err != nil {
		t.Fatal(err)
	}
	repo := repository.NewReadingRepository(baza, rec)
	krivo, ispravno := 1, 2
	o := &models.Reading{StationID: letva, MeasuredAt: time.Now().Add(-3 * time.Hour), LevelCm: &krivo}
	if err := repo.Create(t.Context(), o); err != nil {
		t.Fatal(err)
	}
	if _, err := baza.Exec(`UPDATE record_versions SET version_id = ?, node_id = 'laptop-b', potpis = '', kljuc_autora = '' WHERE entity_id = ?`,
		oznakaIspravka(time.Now().Add(72*time.Hour)), o.ID.String()); err != nil {
		t.Fatal(err)
	}
	o.LevelCm = &ispravno
	if err := repo.Update(t.Context(), o); err != nil {
		t.Fatal(err)
	}
	if _, err := repository.ObnoviPovrsinu(t.Context(), baza, rec); err != nil {
		t.Fatal(err)
	}
	vodostaj := func() (v int) {
		t.Helper()
		if err := baza.QueryRow(`SELECT level_cm FROM readings WHERE id = ?`, o.ID.String()).Scan(&v); err != nil {
			t.Fatal(err)
		}
		return v
	}
	p, err := repository.NestaliIspravci(t.Context(), baza, rec)
	if v := vodostaj(); v != krivo || err != nil || len(p) != 1 {
		t.Fatalf("prije brisanja: vodostaj %d, ispravaka na popisu %d, %v", v, len(p), err)
	}
	w := httptest.NewRecorder()
	h.HandleOcistiKnjigu(w, zahtjevPostavki(http.MethodPost, "/administracija/baza/ocisti-knjigu", url.Values{"sat": {"tocan"}}, kaoAdmin))
	if _, upit := preusmjerenje(t, w); upit.Get("success") != "Iz povijesti izmjena obrisana je 1 neispravna verzija. Zapisi su obnovljeni iz povijesti izmjena." {
		t.Errorf("poruka: %v", upit)
	}
	p, err = repository.NestaliIspravci(t.Context(), baza, rec)
	if v := vodostaj(); v != ispravno || err != nil || len(p) != 0 {
		t.Errorf("nakon brisanja: vodostaj %d, ispravaka na popisu %d, %v", v, len(p), err)
	}
}
