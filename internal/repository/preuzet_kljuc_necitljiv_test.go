package repository

// Preuzimanje ključa mreže dok se jedan račun ne da pročitati. Imena i lozinke su
// izmišljeni.

import (
	"context"
	"database/sql"
	"errors"
	"slices"
	"testing"

	"gocop/internal/models"
)

// Laptop ima svoje izmjene Ivina i Borisova računa i njihovih dužnosti, a Borisov se račun
// ne da pročitati. Ivine se potpišu, a za Borisov se samo javi da nije usklađen, i na
// laptopu ostaje kakav je bio. Poslije popravka potpišu se i njegove.
func TestPreuzetKljucNecitljivRacunNeSmetaDrugima(t *testing.T) {
	p := noveDvijeUprave(t)
	r := p.m.racuni(p.laptop)
	nuzno(t, errors.Join(r.UpdateUser(iskljucen(p.boris)), r.RevokeDuty(p.dBor.ID), r.RevokeDuty(p.dIva.ID)))
	iva := upravaZa(p.iva.ID)
	nuzno(t, r.AddDuty(&iva))
	popravi := kvaroviRacuna["verzija se ne da pročitati"](t, p.laptop, p.boris.ID.String())
	n, err := p.m.preuzmiKljuc(p.laptop)
	javljaNeuskladjen(t, err, p.boris)
	if n == 0 || greskaBaze(ctxRaz, err) {
		t.Errorf("preuzet ključ: %d, %v", n, err)
	}
	if n, err := PotpisiStanjePrava(ctxRaz, p.laptop.db, p.laptop.rec, p.m.potpis); n != 0 || err == nil {
		t.Errorf("sljedeće pokretanje: %d, %v", n, err)
	}
	p.laptop.neuskladjeni = true
	razmijeniKanalom(t, p.m.sva())
	for _, c := range p.m.sva() {
		if !upravaNa(t, c, p.iva) || upravaNa(t, c, p.boris) != (c != p.laptop) {
			t.Errorf("%s: uprava Ive %v, Borisa %v; treba da, a Borisu svugdje osim na laptopu", c.ime, upravaNa(t, c, p.iva), upravaNa(t, c, p.boris))
		}
	}
	popravi()
	p.laptop.neuskladjeni = false
	if n, err := PotpisiStanjePrava(ctxRaz, p.laptop.db, p.laptop.rec, p.m.potpis); n == 0 || err != nil {
		t.Errorf("poslije popravka: %d, %v", n, err)
	}
	razmijeniKanalom(t, p.m.sva())
	for _, c := range p.m.sva() {
		if ima := lozinkaIUkljucen(t, c, p.boris); upravaNa(t, c, p.boris) || ima != p.boris.PasswordHash+"/0" || len(cekaju(t, c)) != 0 {
			t.Errorf("%s: Boris uprava %v, račun %q, čeka %+v", c.ime, upravaNa(t, c, p.boris), ima, cekaju(t, c))
		}
	}
}

// Vlastite izmjene čekaju, jer bi poslije njih svi ostali bez uprave, a jedan od tih
// računa se ne da pročitati. Lozinka iz ureda na Ivinu računu, kojem je uprava istekla,
// svejedno se odbije. Greška baze zaustavi sve.
func TestPreuzetKljucNecitljivRacunUzVlastiteKojeCekaju(t *testing.T) {
	p := noveDvijeUprave(t)
	g := gubitak{m: p.m, k: p.k, laptop: p.laptop, ured: p.ured, u: p.iva, d: upravaZa(p.iva.ID)}
	nuzno(t, p.m.racuni(p.k).AddDuty(&g.d))
	g.dajRok(t)
	novaMilisekunda()
	p.m.izmijeniNa(t, p.ured, p.iva.ID, func(u *models.User) { u.PasswordHash = "iz-ureda" })
	r := p.m.racuni(p.laptop)
	nuzno(t, errors.Join(r.RevokeDuty(p.dAna.ID), r.UpdateUser(iskljucen(p.ana)), p.m.racuni(p.k).RevokeDuty(p.dBor.ID)))
	razmijeniKanalom(t, p.m.sva())
	pomakniSat(t, 2)
	popravi := kvaroviRacuna["verzija se ne da pročitati"](t, p.laptop, p.ana.ID.String())
	p.laptop.neuskladjeni = true

	prije := brojVerzijaUKnjizi(t, p.laptop)
	uBazi(t, p.laptop, `ALTER TABLE prava_na_potvrdi RENAME TO sklonjeno`)
	if n, err := p.m.preuzmiKljuc(p.laptop); n != 0 || !greskaBaze(ctxRaz, err) || brojVerzijaUKnjizi(t, p.laptop) != prije {
		t.Errorf("uz grešku baze: %d, %v, novih verzija %d", n, err, brojVerzijaUKnjizi(t, p.laptop)-prije)
	}
	uBazi(t, p.laptop, `ALTER TABLE sklonjeno RENAME TO prava_na_potvrdi`)

	_, err := PotpisiStanjePrava(ctxRaz, p.laptop.db, p.laptop.rec, p.m.potpis)
	javljaNeuskladjen(t, err, p.ana)
	if !errors.Is(err, ErrZadnjiAdministrator) {
		t.Errorf("preuzet ključ: %v, a vlastite izmjene trebaju čekati", err)
	}
	if ima := odbijeno(t, p.laptop, p.iva); !slices.Equal(ima, []string{opisLozinke}) {
		t.Errorf("odbijeno %q, a treba samo lozinka", ima)
	}
	popravi()
	p.laptop.neuskladjeni = false
	pokreniIznova(t, p.laptop)
	p.upravuImaSamoAna(t, "poslije popravka")
}

// Na laptopu je Ani uprava oduzeta, a dana je Ivi, čiji se račun ne da pročitati. Ivina
// uprava drugdje ne vrijedi, pa se ni Anina ne smije oduzeti: mreža bi ostala bez uprave.
func TestPreuzetKljucNecitljivaNovaUprava(t *testing.T) {
	p := noveDvijeUprave(t)
	p.m.izmijeniNa(t, p.laptop, p.iva.ID, func(u *models.User) { u.IsGlobalAdmin = true })
	nuzno(t, errors.Join(p.m.racuni(p.laptop).RevokeDuty(p.dAna.ID), p.m.racuni(p.k).RevokeDuty(p.dBor.ID)))
	razmijeniKanalom(t, p.m.sva())
	popravi := kvaroviRacuna["verzija se ne da pročitati"](t, p.laptop, p.iva.ID.String())
	_, err := p.m.preuzmiKljuc(p.laptop)
	javljaNeuskladjen(t, err, p.iva)
	if !errors.Is(err, ErrZadnjiAdministrator) {
		t.Errorf("preuzet ključ: %v, a vlastite izmjene trebaju čekati", err)
	}
	p.laptop.neuskladjeni = true
	p.upravuImaSamoAna(t, "uz kvar")
	popravi()
	p.laptop.neuskladjeni = false
	pokreniIznova(t, p.laptop)
	p.upravuImaSamoAna(t, "poslije popravka")
	if ima := stupacRacuna(t, p.laptop, p.iva.ID, "is_global_admin"); ima != "0" {
		t.Errorf("Ivina zastavica na laptopu: %q", ima)
	}
}

// Greška baze nije nečitljiv račun: proba tada stane
func TestProbaUzGreskuBaze(t *testing.T) {
	p := noveDvijeUprave(t)
	nuzno(t, uTransakciji(t, p.laptop, func(tx *sql.Tx) error {
		ctx, prekini := context.WithCancel(ctxRaz)
		prekini()
		necitljivi := map[string]bool{}
		if err := obnoviUProbi(ctx, tx, EntityUsers, p.ana.ID.String(), necitljivi); !greskaBaze(ctx, err) || len(necitljivi) != 0 {
			t.Errorf("prekinuto čitanje: %v, nečitljivi %v", err, necitljivi)
		}
		return nil
	}))
}
