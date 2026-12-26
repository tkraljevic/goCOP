package web

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"gocop/internal/models"
	"gocop/internal/repository"
)

// Kartica „Čeka tebe” smije reći „Ništa te ne čeka.” samo kad je sve pročitano
// i stvarno ničega nema. Kad se bilo koji izvor ne da pročitati, kartica kaže
// što se nije dalo pročitati, uz ono što se pročitalo, bez teksta greške baze.
// Podaci su izmišljeni.
func TestCekaTebeKazeKadNestoNijeProcitano(t *testing.T) {
	kvar := errors.New("baza zauzeta: sqlite busy")
	const nista = "Ništa te ne čeka."

	t.Run("sektor", func(t *testing.T) {
		o := novaOkolinaNaslovne(t)
		ruk := dozvoleUpraveSektora(models.RoleSectorLeader)

		// Sve pročitano i prazno -> „Ništa te ne čeka.”
		o.h.SetIzvori(IzvoriNaslovne{
			Nepredani: func(context.Context, *models.UserPermissions, string) ([]models.VodocuvarskiList, error) {
				return nil, nil
			},
			AktiNaPotpis: func(context.Context, *models.UserPermissions, string) ([]models.Akt, error) { return nil, nil },
			Prijave: func(context.Context, *models.UserPermissions, repository.FiltarPrijava) ([]models.PrijavaSTerena, error) {
				return nil, nil
			},
			Posiljke: func(context.Context, repository.FiltarPosiljki) ([]models.Posiljka, error) { return nil, nil },
		})
		ocekuj(t, "sektor prazno", o.zovi("/naslovna/kartica/za-rijesiti", ruk).Body.String(), []string{nista}, []string{"ne daju pročitati"})

		// Svi izvori padaju -> nema „Ništa te ne čeka.”, piše što nije pročitano
		o.h.SetIzvori(IzvoriNaslovne{
			Nepredani: func(context.Context, *models.UserPermissions, string) ([]models.VodocuvarskiList, error) {
				return nil, kvar
			},
			AktiNaPotpis: func(context.Context, *models.UserPermissions, string) ([]models.Akt, error) { return nil, kvar },
			Prijave: func(context.Context, *models.UserPermissions, repository.FiltarPrijava) ([]models.PrijavaSTerena, error) {
				return nil, kvar
			},
			Posiljke: func(context.Context, repository.FiltarPosiljki) ([]models.Posiljka, error) { return nil, kvar },
		})
		ocekuj(t, "sektor sve palo", o.zovi("/naslovna/kartica/za-rijesiti", ruk).Body.String(),
			[]string{"nepredani dnevni listovi", "akti na potpis", "prijave s terena", "pošiljke na putu", "Pokušaj ponovno."},
			[]string{nista, "sqlite busy"})

		// Akt pročitan, prijave pale -> akt ostaje uz poruku o prijavama
		o.h.SetIzvori(IzvoriNaslovne{
			AktiNaPotpis: func(context.Context, *models.UserPermissions, string) ([]models.Akt, error) {
				return []models.Akt{{ID: "a1", Stupanj: models.PhaseRegular, AreaID: 16}}, nil
			},
			Prijave: func(context.Context, *models.UserPermissions, repository.FiltarPrijava) ([]models.PrijavaSTerena, error) {
				return nil, kvar
			},
		})
		ocekuj(t, "sektor djelomično", o.zovi("/naslovna/kartica/za-rijesiti", ruk).Body.String(),
			[]string{"Akt čeka potpis", "prijave s terena", "Pokušaj ponovno."}, []string{nista, "sqlite busy"})
	})

	t.Run("branjeno podrucje", func(t *testing.T) {
		o := novaOkolinaNaslovne(t)
		ruk := dozvoleRukovoditeljaBP(models.RoleAreaLeader)
		sad := time.Now()

		o.h.SetIzvori(IzvoriNaslovne{
			Listovi: func(context.Context, *models.UserPermissions, repository.FiltarListova) ([]models.VodocuvarskiList, error) {
				return nil, kvar
			},
			Nepredani: func(context.Context, *models.UserPermissions, string) ([]models.VodocuvarskiList, error) {
				return nil, kvar
			},
			Prijave: func(context.Context, *models.UserPermissions, repository.FiltarPrijava) ([]models.PrijavaSTerena, error) {
				return nil, kvar
			},
			Posiljke: func(context.Context, repository.FiltarPosiljki) ([]models.Posiljka, error) { return nil, kvar },
		})
		ocekuj(t, "područje sve palo", o.zovi("/naslovna/kartica/za-rijesiti", ruk).Body.String(),
			[]string{"dnevni listovi za ovjeru", "nepredani dnevni listovi", "prijave s terena", "pošiljke na putu", "Pokušaj ponovno."},
			[]string{nista, "sqlite busy"})

		o.h.SetIzvori(IzvoriNaslovne{
			Listovi: func(context.Context, *models.UserPermissions, repository.FiltarListova) ([]models.VodocuvarskiList, error) {
				return nil, kvar
			},
			Prijave: func(context.Context, *models.UserPermissions, repository.FiltarPrijava) ([]models.PrijavaSTerena, error) {
				return []models.PrijavaSTerena{{ID: "p1", Vrsta: models.PrijavaPrijava, Naslov: "oštećen nasip", ObjavljenoAt: &sad}}, nil
			},
		})
		ocekuj(t, "područje djelomično", o.zovi("/naslovna/kartica/za-rijesiti", ruk).Body.String(),
			[]string{"oštećen nasip", "dnevni listovi za ovjeru"}, []string{nista})
	})

	t.Run("dionica", func(t *testing.T) {
		o := novaOkolinaNaslovne(t)
		ruk := dozvoleNaslovne(false)
		ruk.User.Duties = []models.Duty{duznostDionica(models.RoleSectionLeader, "B.16.2")}

		o.h.SetIzvori(IzvoriNaslovne{
			CekajuParafu: func(context.Context, *models.UserPermissions, int) ([]models.VodocuvarskiList, error) {
				return nil, kvar
			},
			Prijave: func(context.Context, *models.UserPermissions, repository.FiltarPrijava) ([]models.PrijavaSTerena, error) {
				return nil, kvar
			},
			Posiljke: func(context.Context, repository.FiltarPosiljki) ([]models.Posiljka, error) { return nil, kvar },
		})
		ocekuj(t, "dionica sve palo", o.zovi("/naslovna/kartica/za-rijesiti", ruk).Body.String(),
			[]string{"dnevni listovi za parafu", "prijave s terena", "pošiljke na putu", "Pokušaj ponovno."},
			[]string{nista, "sqlite busy"})
	})

	t.Run("uprava i dezurni", func(t *testing.T) {
		o := novaOkolinaNaslovne(t)
		admin := dozvoleNaslovne(true)
		o.h.SetIzvori(IzvoriNaslovne{
			Prava:      func(context.Context) (int, string, error) { return 0, "", kvar },
			Djelatnici: func() ([]models.User, error) { return nil, kvar },
		})
		ocekuj(t, "admin palo", o.zovi("/naslovna/kartica/za-rijesiti", admin).Body.String(),
			[]string{"promjene prava", "djelatnici", "Pokušaj ponovno."}, []string{nista, "sqlite busy"})

		dez := dozvoleNaslovne(false, models.RoleOperator)
		dez.User.Duties[0].SectorID = nizNaslovne("B")
		o.h.SetIzvori(IzvoriNaslovne{
			Posiljke: func(context.Context, repository.FiltarPosiljki) ([]models.Posiljka, error) { return nil, kvar },
		})
		ocekuj(t, "dežurni pošiljke pale", o.zovi("/naslovna/kartica/za-rijesiti", dez).Body.String(),
			[]string{"pošiljke na putu", "Pokušaj ponovno."}, []string{nista, "sqlite busy"})
	})

	t.Run("skladistar", func(t *testing.T) {
		ctx := context.Background()
		sk := []models.Skladiste{{ID: "s1", Sektor: "B", Naziv: "Skladište Proba"}}
		h := &DashboardHandler{izvori: IzvoriNaslovne{
			Posiljke:        func(context.Context, repository.FiltarPosiljki) ([]models.Posiljka, error) { return nil, kvar },
			PopisiSredstava: func(context.Context, string, string, int) ([]models.Popis, error) { return nil, kvar },
		}}
		k := h.popisiZaRijesiti(ctx, sk, false, time.Date(2026, 12, 15, 10, 0, 0, 0, models.Zagreb), neprocitanoNaslovne{})
		if k.Prazno == nil || k.Prazno.Vrsta != PraznoNedostupno || strings.Contains(k.Prazno.Tekst, nista) {
			t.Fatalf("skladištar u prosincu bez izvora: %+v", k.Prazno)
		}
		if !strings.Contains(k.Prazno.Tekst, "pošiljke na putu") || !strings.Contains(k.Prazno.Tekst, "godišnji popisi skladišta") {
			t.Errorf("skladištar tekst: %q", k.Prazno.Tekst)
		}
		if len(k.Redovi) != 0 {
			t.Errorf("skladištar ne smije tvrditi da popis nije započet kad čitanje nije uspjelo: %+v", k.Redovi)
		}
	})

	t.Run("ovlastenik ugovora", func(t *testing.T) {
		o := novaOkolinaNaslovne(t)
		ovl := dozvoleNaslovne(false, models.RoleContractOfficerA2)
		ovl.User.Duties[0].SectorID, ovl.User.Duties[0].AreaID = nizNaslovne("B"), brojNaslovne(16)
		o.h.SetIzvori(IzvoriNaslovne{
			DnevniciUsluga: func(context.Context, int) ([]models.Journal, error) {
				return []models.Journal{{ID: "j1", Kind: models.JournalKindMaintenanceA02, AreaID: 16}}, nil
			},
			ListoviDnevnika: func(context.Context, string) ([]models.JournalSheet, error) { return nil, kvar },
			Zapisi:          func(context.Context, string) ([]models.JournalEntry, error) { return nil, kvar },
		})
		ocekuj(t, "ovlaštenik palo", o.zovi("/naslovna/kartica/za-rijesiti", ovl).Body.String(),
			[]string{"listovi dnevnika", "upisi dnevnika", "Pokušaj ponovno."}, []string{nista, "sqlite busy"})
	})

	t.Run("vise uloga", func(t *testing.T) {
		red := RedakKartice{Glavno: "Akt čeka potpis", URL: "/akti/a1"}
		k1 := KarticaNaslovne{ID: kZaRijesiti, Redovi: []RedakKartice{red}, Napomena: "Trenutačno se ne daju pročitati: prijave s terena. Pokušaj ponovno."}
		k2 := nedostupna(kZaRijesiti, "Trenutačno se ne daju pročitati: pošiljke na putu. Pokušaj ponovno.")
		spoj := spojiZaRijesiti([]KarticaNaslovne{k1, k2})
		if spoj.Broj != 1 || spoj.Prazno != nil || !strings.Contains(spoj.Napomena, "prijave s terena") || !strings.Contains(spoj.Napomena, "pošiljke na putu") {
			t.Errorf("spojeno s retkom i nedostupnim: %+v", spoj)
		}
		spoj2 := spojiZaRijesiti([]KarticaNaslovne{
			nedostupna(kZaRijesiti, "Prvo nije pročitano."),
			nedostupna(kZaRijesiti, "Drugo nije pročitano."),
		})
		if spoj2.Prazno == nil || spoj2.Prazno.Vrsta != PraznoNedostupno || !strings.Contains(spoj2.Prazno.Tekst, "Prvo") || !strings.Contains(spoj2.Prazno.Tekst, "Drugo") {
			t.Errorf("spojeno dva nedostupna: %+v", spoj2.Prazno)
		}
	})
}
