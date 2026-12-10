package service

import (
	"context"
	"database/sql"
	"errors"
	"strings"
	"testing"
	"time"

	"gocop/internal/models"
	"gocop/internal/repository"
)

// Dvoje zaprima istu pošiljku u isto vrijeme, ili se zahtjev ponovi dok prvi
// još čeka bazu: oba pročitaju da je cijela pošiljka na putu, ali upisati
// smije samo prvi. Drugi dobije poruku, a zaprimljeno ne prijeđe poslano.
// Isto vrijedi kad jedan zaprima, a drugi otpisuje manjak.
func TestZaprimanjeIstodobnoSamoJednom(t *testing.T) {
	zaprimi := func(s *MtsService, ctx context.Context, u *models.User, uprava *models.UserPermissions, veza string) error {
		_, err := s.Zaprimi(ctx, u, uprava, Zaprimanje{VezaID: veza, Kolicina: 30, Preuzeo: "Ivo Ivić"})
		return err
	}
	otpisi := func(s *MtsService, ctx context.Context, u *models.User, uprava *models.UserPermissions, veza string) error {
		_, err := s.OtpisiManjak(ctx, u, uprava, veza, "vreće poderane pri utovaru")
		return err
	}
	for _, k := range []struct {
		opis        string
		prvi, drugi func(*MtsService, context.Context, *models.User, *models.UserPermissions, string) error
	}{
		{"dva zaprimanja", zaprimi, zaprimi},
		{"zaprimanje i manjak", zaprimi, otpisi},
		{"dva manjka", otpisi, otpisi},
	} {
		t.Run(k.opis, func(t *testing.T) {
			s, sk, ctx, u, uprava, baza := pripremiMtsIBazu(t)
			sviNaPut(s)
			drugo := &models.Skladiste{Sektor: "B", AreaID: 34, Naziv: "CS Draž", Aktivno: true}
			if err := s.SpremiSkladiste(ctx, uprava, drugo); err != nil {
				t.Fatal(err)
			}
			if _, err := s.Provedi(ctx, u, uprava, Zahvat{Vrsta: models.PrometPrimka, SkladisteID: sk.ID, VrstaID: "lopata", Kolicina: 100}); err != nil {
				t.Fatal(err)
			}
			redci, err := s.Provedi(ctx, u, uprava, Zahvat{Vrsta: models.PrometPrijenos, SkladisteID: sk.ID, NaSkladisteID: drugo.ID, VrstaID: "lopata", Kolicina: 30})
			if err != nil {
				t.Fatal(err)
			}
			veza := redci[0].VezaID

			// druga veza drži pravo pisanja, pa oba zahvata pročitaju pošiljku
			// i stanu pred upisom, kao kad se dva zahtjeva preklope; veze su
			// otvorene unaprijed, da zahvati ne čekaju otvaranje nove
			otvoriVeze(t, baza, 4)
			drzi, err := baza.Conn(ctx)
			if err != nil {
				t.Fatal(err)
			}
			if _, err := drzi.ExecContext(ctx, `BEGIN IMMEDIATE`); err != nil {
				t.Fatal(err)
			}
			greske := make(chan error, 2)
			for _, zahvat := range []func(*MtsService, context.Context, *models.User, *models.UserPermissions, string) error{k.prvi, k.drugi} {
				go func() { greske <- zahvat(s, ctx, u, uprava, veza) }()
			}
			cekajUpise(baza, 3)
			if _, err := drzi.ExecContext(ctx, `ROLLBACK`); err != nil {
				t.Fatal(err)
			}
			drzi.Close()

			var odbijeno []error
			for range 2 {
				if err := <-greske; err != nil {
					odbijeno = append(odbijeno, err)
				}
			}
			if len(odbijeno) != 1 {
				t.Fatalf("upisati smije samo jedan zahvat, odbijeno: %v", odbijeno)
			}
			// drugi je redovito pročitao pošiljku prije upisa prvoga; pod
			// sporim race nadzorom katkad tek poslije, pa ga odbije već čitanje
			if p := odbijeno[0].Error(); !strings.Contains(p, "u međuvremenu") && !strings.Contains(p, "više nema na putu") {
				t.Errorf("poruka drugome: %v", p)
			}
			var zaprimljeno float64
			if err := baza.QueryRowContext(ctx, `SELECT COALESCE(SUM(kolicina), 0) FROM mts_promet WHERE veza_id = ? AND kolicina > 0`, veza).Scan(&zaprimljeno); err != nil {
				t.Fatal(err)
			}
			if zaprimljeno != 30 {
				t.Errorf("zaprimljeno %v od poslanih 30", zaprimljeno)
			}
			if p, err := s.NaPutu(ctx, repository.FiltarPosiljki{}); err != nil || len(p) != 0 {
				t.Errorf("ništa ne smije ostati na putu: %+v %v", p, err)
			}
		})
	}
}

// Poruka drugome kaže što nije upisano, tko je bio prvi i kad, i što sad;
// ostale greške prolaze kakve jesu.
func TestUMeduvremenuPoruka(t *testing.T) {
	p := models.Posiljka{Slanje: models.Promet{Jedinica: "kom"}}
	danas := time.Now().In(models.Zagreb)
	jucer := time.Date(2026, 12, 3, 9, 40, 0, 0, models.Zagreb)
	for _, k := range []struct {
		opis   string
		manje  repository.NaPutuManje
		poruka string
	}{
		{"zaprimljeno", repository.NaPutuManje{Tko: "Pero Perić", Kad: danas},
			"Pošiljka nije zaprimljena: Pero Perić je pošiljku u međuvremenu zaprimio (u " + danas.Format("15:04") + "). Ništa nije promijenjeno."},
		{"otpisan manjak, jučer", repository.NaPutuManje{Tko: "Pero Perić", Kad: jucer, Otpis: true},
			"Pošiljka nije zaprimljena: Pero Perić je u međuvremenu otpisao manjak pošiljke (3. 12. 2026. u 09:40). Ništa nije promijenjeno."},
		{"djelomično", repository.NaPutuManje{Ostalo: 5, Kad: jucer},
			"Pošiljka nije zaprimljena: netko je u međuvremenu zaprimio dio pošiljke (3. 12. 2026. u 09:40), pa je na putu ostalo još 5 kom. Ništa nije promijenjeno; upiši koliko je stiglo."},
		{"nema pošiljke", repository.NaPutuManje{},
			"Pošiljka nije zaprimljena: te pošiljke više nema na putu. Ništa nije promijenjeno."},
	} {
		if err := uMeduvremenu(&k.manje, p, "Pošiljka nije zaprimljena", "upiši koliko je stiglo."); err == nil || err.Error() != k.poruka {
			t.Errorf("%s:\n%v\nočekivano\n%s", k.opis, err, k.poruka)
		}
	}
	druga := errors.New("disk je pun")
	if err := uMeduvremenu(druga, p, "Pošiljka nije zaprimljena", ""); !errors.Is(err, druga) {
		t.Errorf("druga greška: %v", err)
	}
}

// otvoriVeze otvori toliko veza s bazom odjednom i vrati ih u bazen
func otvoriVeze(t *testing.T, baza *sql.DB, n int) {
	t.Helper()
	var veze []*sql.Conn
	for range n {
		c, err := baza.Conn(context.Background())
		if err != nil {
			t.Fatal(err)
		}
		veze = append(veze, c)
	}
	for _, c := range veze {
		c.Close()
	}
}

// cekajUpise čeka da baza ima toliko zauzetih veza neko vrijeme zaredom:
// zahvati su pročitali pošiljku i čekaju pravo pisanja. Najdulje tri
// sekunde, jer zahvat odustaje nakon pet (busy_timeout).
func cekajUpise(baza *sql.DB, veza int) {
	kraj := time.Now().Add(3 * time.Second)
	for mirno := 0; mirno < 20 && time.Now().Before(kraj); time.Sleep(10 * time.Millisecond) {
		if baza.Stats().InUse >= veza {
			mirno++
		} else {
			mirno = 0
		}
	}
}
