package repository

import (
	"context"
	"database/sql"
	"errors"
	"testing"
	"time"

	"gocop/internal/db"
	"gocop/internal/models"
)

// nacrtInventure upisuje skladište s 46 lopata, od kojih su 4 stigle poslije
// dana inventure, i nacrt inventure u kojem su prebrojane 44
func nacrtInventure(t *testing.T, n *cvor) (*MtsRepository, *models.Popis) {
	t.Helper()
	repo := NewMtsRepository(n.db, n.rec)
	nuzno(t, repo.OsigurajKatalog(ctxRaz))
	sk := &models.Skladiste{Sektor: "B", AreaID: 16, Naziv: "Skladište Ribnjak", Aktivno: true}
	nuzno(t, repo.SaveSkladiste(ctxRaz, sk))
	dan := time.Date(2026, 9, 30, 0, 0, 0, 0, models.Zagreb)
	redak := func(dan time.Time, k float64) models.Promet {
		return models.Promet{Datum: dan, VrstaID: "lopata", Kolicina: k, Vrsta: models.PrometPrimka, Sektor: "B", SkladisteID: sk.ID, UserName: "Petra Perić"}
	}
	nuzno(t, repo.SavePromet(ctxRaz, []models.Promet{redak(dan.AddDate(0, 0, -5), 42), redak(dan.AddDate(0, 0, 2), 4)}))
	p := &models.Popis{SkladisteID: sk.ID, Sektor: "B", Dan: dan, Godina: 2026, Izradio: "Petra Perić",
		Stavke: []models.PopisnaStavka{{VrstaID: "lopata", Utvrdjeno: 44, Knjizno: 42}}}
	nuzno(t, repo.SavePopis(ctxRaz, p))
	return repo, p
}

// uskladiLopate zaključuje nacrt i vraća usklađenje za dvije lopate
func uskladiLopate(z *Zakljucenje) ([]models.Promet, error) {
	sad := time.Date(2026, 10, 1, 9, 0, 0, 0, models.Zagreb)
	z.Popis.ZakljucenoAt = &sad
	return []models.Promet{{Datum: z.Popis.Dan, VrstaID: "lopata", Kolicina: 2, Vrsta: models.PrometPopis, Sektor: "B", SkladisteID: z.Popis.SkladisteID, PopisID: z.Popis.ID}}, nil
}

// Zaključenje pročita nacrt, katalog i oba stanja, a dok traje nitko drugi ne
// može upisati promet. Usklađenje i zaključena inventura upisuju se zajedno,
// a drugo zaključenje ne mijenja ništa.
func TestZakljuciPopisUJednojTransakciji(t *testing.T) {
	n := noviCvor(t, "ured")
	repo, p := nacrtInventure(t, n)
	var put, ime string
	var broj int
	nuzno(t, n.db.QueryRow(`PRAGMA database_list`).Scan(&broj, &ime, &put))
	drugi, err := sql.Open("sqlite", db.Adresa(put, "_pragma=busy_timeout(0)"))
	nuzno(t, err)
	defer drugi.Close()
	uTijeku := false
	nuzno(t, repo.ZakljuciPopis(ctxRaz, p.ID, func(z *Zakljucenje) ([]models.Promet, error) {
		uTijeku = true
		if len(z.Popis.Stavke) != 1 || z.Popis.Stavke[0].Utvrdjeno != 44 || len(z.Vrste) == 0 {
			t.Errorf("pročitano: %+v, vrsta %d", z.Popis, len(z.Vrste))
		}
		if len(z.NaDan) != 1 || z.NaDan[0].Kolicina != 42 || len(z.Sada) != 1 || z.Sada[0].Kolicina != 46 {
			t.Errorf("stanje na dan %+v, sada %+v", z.NaDan, z.Sada)
		}
		if _, err := drugi.Exec(`UPDATE mts_promet SET kolicina = 0`); err == nil {
			t.Error("promet se promijenio usred zaključenja")
		}
		return uskladiLopate(z)
	}))
	if !uTijeku {
		t.Fatal("zaključenje nije pročitalo stanje")
	}
	if k := stanjeLopata(t, repo, p.SkladisteID); k != 48 {
		t.Errorf("stanje poslije zaključenja %v, očekivano 48", k)
	}
	if cur, err := repo.GetPopis(ctxRaz, p.ID); err != nil || !cur.Zakljucen() {
		t.Errorf("popis poslije zaključenja: %+v, %v", cur, err)
	}
	nuzno(t, repo.ZakljuciPopis(ctxRaz, p.ID, func(*Zakljucenje) ([]models.Promet, error) {
		t.Error("zaključena inventura zaključuje se ponovno")
		return nil, nil
	}))
}

// Kad se nešto ne da pročitati ili upisati, ili se inventura ne smije
// zaključiti, nacrt ostaje nacrt, a promet i knjiga verzija kakvi su bili
func TestZakljuciPopisSveIliNista(t *testing.T) {
	naredba := func(q string) func(*testing.T, *cvor) {
		return func(t *testing.T, n *cvor) {
			t.Helper()
			_, err := n.db.Exec(q)
			nuzno(t, err)
		}
	}
	neSmije := errors.New("prazna inventura")
	for _, sl := range []struct {
		ime      string
		pokvari  func(*testing.T, *cvor)
		poslije  func(*testing.T, *cvor)
		uskladi  func(z *Zakljucenje) ([]models.Promet, error)
		drugi    string
		ocekivan error
	}{
		{ime: "upis popisa", pokvari: naredba(`CREATE TRIGGER pukni BEFORE UPDATE ON mts_popisi BEGIN SELECT RAISE(ABORT, 'pukni'); END`)},
		{ime: "upis usklađenja", pokvari: naredba(`CREATE TRIGGER pukni BEFORE INSERT ON mts_promet BEGIN SELECT RAISE(ABORT, 'pukni'); END`)},
		{ime: "katalog", pokvari: naredba(`ALTER TABLE mts_vrste RENAME COLUMN napomena TO drugo`), poslije: naredba(`ALTER TABLE mts_vrste RENAME COLUMN drugo TO napomena`)},
		{ime: "stanje", pokvari: naredba(`ALTER TABLE mts_promet RENAME COLUMN kolicina TO drugo`), poslije: naredba(`ALTER TABLE mts_promet RENAME COLUMN drugo TO kolicina`)},
		{ime: "nečitljiv nacrt", pokvari: naredba(`ALTER TABLE mts_popisi RENAME COLUMN napomena TO drugo`), poslije: naredba(`ALTER TABLE mts_popisi RENAME COLUMN drugo TO napomena`)},
		{ime: "ne smije se zaključiti", uskladi: func(*Zakljucenje) ([]models.Promet, error) { return nil, neSmije }, ocekivan: neSmije},
		{ime: "obrisana u međuvremenu", drugi: "nema-je"},
	} {
		t.Run(sl.ime, func(t *testing.T) {
			n := noviCvor(t, "ured")
			repo, p := nacrtInventure(t, n)
			prije, id, uskladi := verzijaUKnjizi(t, n), p.ID, uskladiLopate
			if sl.pokvari != nil {
				sl.pokvari(t, n)
			}
			if sl.uskladi != nil {
				uskladi = sl.uskladi
			}
			if sl.drugi != "" {
				id = sl.drugi
			}
			if err := repo.ZakljuciPopis(ctxRaz, id, uskladi); err == nil || (sl.ocekivan != nil && !errors.Is(err, sl.ocekivan)) {
				t.Fatalf("zaključenje: %v", err)
			}
			if sl.poslije != nil {
				sl.poslije(t, n)
			}
			if k := stanjeLopata(t, repo, p.SkladisteID); k != 46 {
				t.Errorf("stanje %v, očekivano 46", k)
			}
			if cur, err := repo.GetPopis(ctxRaz, p.ID); err != nil || cur.Zakljucen() {
				t.Errorf("popis poslije neuspjeha: %+v, %v", cur, err)
			}
			if poslije := verzijaUKnjizi(t, n); poslije != prije {
				t.Errorf("knjiga: %d verzija prije, %d poslije", prije, poslije)
			}
		})
	}
	n := noviCvor(t, "ured")
	repo, p := nacrtInventure(t, n)
	prekinuto, prekini := context.WithCancel(ctxRaz)
	prekini()
	if err := repo.ZakljuciPopis(prekinuto, p.ID, uskladiLopate); err == nil {
		t.Error("prekinut zahtjev je zaključio inventuru")
	}
}
