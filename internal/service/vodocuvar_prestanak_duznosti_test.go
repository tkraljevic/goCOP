package service

import (
	"context"
	"errors"
	"testing"
	"time"

	"gocop/internal/ledger"
	"gocop/internal/models"
	"gocop/internal/repository"
)

// Vodočuvar kojem zaduženje prestane (istekne privremena dužnost ili bude
// opozvana) svoj nepredani list za dan kad je zaduženje vrijedilo dopunjuje i
// predaje kad taj dan prođe, da ne ostane nepredan. Nov list bez zaduženja se ne
// otvara, a ni nacrt za dan nakon prestanka zaduženja ne sprema se. Osobe su
// izmišljene: vodočuvar Pero Perić.
func TestNacrtSePredajeNakonPrestankaDuznosti(t *testing.T) {
	for naziv, prestanak := range map[string]func(t *testing.T, o *okolinaVodocuvara, users *repository.UserRepository, pero *models.User){
		"istek privremene dužnosti": func(t *testing.T, o *okolinaVodocuvara, _ *repository.UserRepository, pero *models.User) {
			if _, err := o.baza.Exec(`UPDATE duties SET is_temporary = 1, expires_at = ? WHERE user_id = ?`, time.Now().Add(-2*time.Second).UTC(), pero.ID.String()); err != nil {
				t.Fatal(err)
			}
		},
		"opoziv dužnosti": func(t *testing.T, _ *okolinaVodocuvara, users *repository.UserRepository, pero *models.User) {
			duznosti, err := users.GetDutiesForUser(pero.ID)
			if err != nil || len(duznosti) != 1 {
				t.Fatalf("Perina zaduženja: %v %+v", err, duznosti)
			}
			if err := users.RevokeDuty(duznosti[0].ID); err != nil {
				t.Fatal(err)
			}
		},
	} {
		t.Run(naziv, func(t *testing.T) {
			o := novaOkolinaVodocuvara(t)
			ctx := context.Background()
			pero, _ := o.vdVodocuvarUBazi(t)
			users := repository.NewUserRepository(o.baza, ledger.New(o.baza, "test"))
			// Pero je vodočuvar od prije mjesec dana
			mjesecDana := time.Now().AddDate(0, 0, -30).UTC()
			for _, q := range []string{
				`UPDATE record_versions SET created_at = ? WHERE entity = 'duties' AND entity_id IN (SELECT id FROM duties WHERE user_id = ?)`,
				`UPDATE duties SET created_at = ? WHERE user_id = ?`,
			} {
				if _, err := o.baza.Exec(q, mjesecDana, pero.ID.String()); err != nil {
					t.Fatal(err)
				}
			}
			o.vs.sad = time.Now
			n := time.Now().In(models.Zagreb)
			danas := time.Date(n.Year(), n.Month(), n.Day(), 0, 0, 0, 0, models.Zagreb)
			sutra := danas.AddDate(0, 0, 1)

			s := o.osobaIzBaze(t, pero)
			nacrt, err := o.vs.Spremi(ctx, s, danas, vdUnos("obilazak nasipa"), false)
			if err != nil {
				t.Fatalf("današnji nacrt: %v", err)
			}
			if _, err := o.vs.Spremi(ctx, s, sutra, vdUnos("obilazak ustave"), false); err != nil {
				t.Fatalf("nacrt za sutra: %v", err)
			}

			prestanak(t, o, users, pero)
			bivsi := o.osobaIzBaze(t, pero)
			if VodiDnevnik(bivsi) {
				t.Fatal("Pero i dalje ima zaduženje vodočuvara")
			}

			// upozorenje ostaje za list iz vremena zaduženja, ali ne i za dan
			// poslije njega
			o.vs.sad = func() time.Time { return sutra.AddDate(0, 0, 1).Add(10 * time.Hour) }
			usporediOznake(t, "nepredani poslije prestanka", o.idNepredanih(t, bivsi), nacrt.ID)
			o.vs.sad = time.Now
			if _, err := o.vs.Pripremi(ctx, bivsi, danas); !errors.Is(err, ErrSamoStariListovi) {
				t.Errorf("nacrt dok mu dan nije prošao: %v", err)
			}

			// kad dan prođe, nacrt se otvara, dopunjuje i predaje
			o.vs.sad = func() time.Time { return sutra.Add(time.Hour) }
			if l, err := o.vs.Pripremi(ctx, bivsi, danas); err != nil || l.ID != nacrt.ID {
				t.Fatalf("nacrt nakon prestanka zaduženja: %+v %v", l, err)
			}
			predan, err := o.vs.Spremi(ctx, bivsi, danas, vdUnos("obilazak nasipa i predaja ključeva"), true)
			if err != nil {
				t.Fatalf("predaja nakon prestanka zaduženja: %v", err)
			}
			if predan.ID != nacrt.ID || !predan.Predan() || predan.Opis != "obilazak nasipa i predaja ključeva" {
				t.Errorf("predan list: %+v", predan)
			}
			if l := o.vdListIzBaze(t, pero, danas); l == nil || !l.Predan() || l.Broj != nacrt.Broj {
				t.Errorf("list u bazi: %+v", l)
			}

			// sutra zaduženje više ne vrijedi: nacrt za sutra se ne sprema,
			// a nov list se ne otvara
			o.vs.sad = func() time.Time { return sutra.AddDate(0, 0, 1).Add(time.Hour) }
			if _, err := o.vs.Spremi(ctx, bivsi, sutra, vdUnos("obilazak ustave i crpne stanice"), false); !errors.Is(err, ErrNijeVodocuvar) {
				t.Errorf("nacrt za dan nakon prestanka zaduženja: %v", err)
			}
			if l := o.vdListIzBaze(t, pero, sutra); l == nil || l.Opis != "obilazak ustave" {
				t.Errorf("nacrt za sutra promijenjen: %+v", l)
			}
			if _, err := o.vs.Pripremi(ctx, bivsi, sutra.AddDate(0, 0, 1)); !errors.Is(err, ErrNijeVodocuvar) {
				t.Errorf("nov list bez zaduženja: %v", err)
			}
		})
	}
}

// osobaIzBaze je osoba iz baze sa zaduženjima koja sada vrijede, kakvu je
// servisu daje web
func (o *okolinaVodocuvara) osobaIzBaze(t *testing.T, u *models.User) *models.User {
	t.Helper()
	cijeli, err := o.vs.users.GetUserByID(u.ID)
	if err != nil || cijeli == nil {
		t.Fatalf("osoba iz baze: %v", err)
	}
	return cijeli
}
