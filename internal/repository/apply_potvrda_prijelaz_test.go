package repository

import (
	"slices"
	"testing"
	"time"

	"gocop/internal/models"
)

// Dok prijelaz mreže čeka zbog zapisa s vremenom koje još nije došlo,
// računalo s ključem kaže o čijim se računima radi. Nakon brisanja tih zapisa
// i novog pokretanja popis je prazan.
func TestPrijelazCeka(t *testing.T) {
	m := novaMrezaBezPrijelaza(t, laptopMreze)
	k := m.kljucem
	racuni := NewUserRepository(k.db, k.rec)
	ana, iva, mato, obrisan := noviAdmin("ana.anic"), noviAdmin("iva.ivic"), noviAdmin("mato.matic"), noviAdmin("pero.peric")
	for _, u := range []*models.User{&ana, &iva, &mato, &obrisan} {
		nuzno(t, racuni.CreateUser(u, nil))
		u.Phone = "099 1"
		nuzno(t, racuni.UpdateUser(u))
	}
	d := upravaZa(iva.ID)
	nuzno(t, racuni.AddDuty(&d))
	d.Title = "Uprava"
	nuzno(t, racuni.UpdateDuty(&d))
	ceka := func(kada string, treba ...string) {
		t.Helper()
		ima, err := PrijelazCeka(ctxRaz, k.db, m.potpis)
		nuzno(t, err)
		if !slices.Equal(ima, treba) {
			t.Errorf("%s: prijelaz čeka %q, a treba %q", kada, ima, treba)
		}
	}
	ceka("bez neispravnih")

	uBuducnost(t, k, ana.ID)
	novaMilisekunda()
	uBuducnost(t, k, obrisan.ID)
	uBazi(t, k, `UPDATE record_versions SET version_id = ? WHERE version_id =
		(SELECT MAX(version_id) FROM record_versions WHERE entity = 'duties' AND entity_id = ?)`,
		oznakaU(time.Now().Add(72*time.Hour), 2), d.ID.String())
	uBazi(t, k, `UPDATE users SET password_hash = 'zatecena'`)
	uBazi(t, k, `DELETE FROM users WHERE id = ?`, obrisan.ID.String())
	if _, err := PotpisiStanjePrava(ctxRaz, k.db, k.rec, m.potpis); err == nil {
		t.Fatal("prijelaz nije čekao")
	}
	ceka("uz neispravne", imeRacuna(ana), imeRacuna(iva), "račun kojeg na ovom računalu više nema")
	if ima, err := PrijelazCeka(ctxRaz, k.db, nil); err != nil || len(ima) != 0 {
		t.Errorf("računalo bez ključa mreže: %q %v", ima, err)
	}

	_, err := k.rec.ObrisiNeispravne(ctxRaz, time.Now(), true)
	nuzno(t, err)
	pokreniIznova(t, k)
	_, err = PotpisiStanjePrava(ctxRaz, k.db, k.rec, m.potpis)
	nuzno(t, err)
	ceka("nakon brisanja")
	uBuducnost(t, k, mato.ID)
	ceka("prijelaz je potpisan")
}

// Greška pri čitanju ide dalje, a ne prikazuje se kao da ništa ne čeka
func TestPrijelazCekaGreska(t *testing.T) {
	for ime, kvar := range map[string]string{
		"mreža":    `ALTER TABLE network RENAME COLUMN public_key TO x`,
		"knjiga":   `ALTER TABLE record_versions RENAME COLUMN channel TO x`,
		"dužnosti": `ALTER TABLE duties RENAME COLUMN user_id TO x`,
		"računi":   `ALTER TABLE users RENAME COLUMN username TO x`,
	} {
		m := novaMrezaBezPrijelaza(t, laptopMreze)
		k := m.kljucem
		u := noviAdmin("ana.anic")
		nuzno(t, NewUserRepository(k.db, k.rec).CreateUser(&u, nil))
		uBuducnost(t, k, u.ID)
		uBazi(t, k, kvar)
		if ima, err := PrijelazCeka(ctxRaz, k.db, m.potpis); err == nil {
			t.Errorf("%s: %q bez greške", ime, ima)
		}
	}
	m := novaMrezaBezPrijelaza(t, laptopMreze)
	nuzno(t, m.kljucem.db.Close())
	if _, err := PrijelazCeka(ctxRaz, m.kljucem.db, m.potpis); err == nil {
		t.Error("zatvorena baza bez greške")
	}
}
