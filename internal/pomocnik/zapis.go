package pomocnik

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"time"
)

// Ishodi poziva u zapisu
const (
	IshodUspjeh   = "uspjeh"
	IshodGreska   = "greska"
	IshodOdbijen  = "odbijeno"
	IshodNepoznat = "nepoznat-alat"
)

// najviseZnakovaZapisa: ulaz i greška u zapisu su skraćeni; odgovor alata
// se ne zapisuje, pa u zapisu nema osobnih podataka iz odgovora
const najviseZnakovaZapisa = 500

// Poziv je jedan redak zapisa poziva: tko, koji alat, s kojim ulazom, kad,
// koliko je trajalo i kako je završilo
type Poziv struct {
	Vrijeme    time.Time
	KorisnikID string
	Alat       string
	Ulaz       string
	Trajanje   time.Duration
	Ishod      string
	Greska     string
	Izvor      string
}

// noviPoziv slaže redak zapisa iz poziva i njegova ishoda
func noviPoziv(k Korisnik, alat string, ulaz json.RawMessage, izvor string, pocetak time.Time, trajanje time.Duration, err error) Poziv {
	p := Poziv{Vrijeme: pocetak.UTC(), Alat: skrati(alat), Ulaz: skrati(string(ulaz)), Trajanje: trajanje,
		Ishod: ishod(err), Izvor: skrati(izvor)}
	if k.User != nil {
		p.KorisnikID = k.User.ID.String()
	}
	if err != nil {
		p.Greska = skrati(tekstZapisa(err))
	}
	return p
}

// ishod poziva po grešci
func ishod(err error) string {
	switch {
	case err == nil:
		return IshodUspjeh
	case errors.Is(err, ErrNepoznatAlat):
		return IshodNepoznat
	case errors.Is(err, ErrAlatNedostupan), errors.Is(err, ErrBezKorisnika):
		return IshodOdbijen
	}
	return IshodGreska
}

// skrati reže tekst zapisa na najviseZnakovaZapisa znakova
func skrati(s string) string {
	return skratiNa(s, najviseZnakovaZapisa)
}

// ZapisPoziva je zapis poziva u tablici pomocnik_pozivi baze čvora
// (gocop.db). Tablica je lokalna: nije u knjizi verzija i ne putuje
// razmjenom, kao peer_sync.
type ZapisPoziva struct {
	db *sql.DB
}

// NoviZapisPoziva piše u bazu čvora
func NoviZapisPoziva(db *sql.DB) *ZapisPoziva {
	return &ZapisPoziva{db: db}
}

// Zapisi dodaje poziv u zapis
func (z *ZapisPoziva) Zapisi(ctx context.Context, p Poziv) error {
	_, err := z.db.ExecContext(ctx, `INSERT INTO pomocnik_pozivi
		(vrijeme, korisnik_id, alat, ulaz, trajanje_ms, ishod, greska, izvor)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?)`,
		p.Vrijeme, p.KorisnikID, p.Alat, p.Ulaz, p.Trajanje.Milliseconds(), p.Ishod, p.Greska, p.Izvor)
	return err
}
