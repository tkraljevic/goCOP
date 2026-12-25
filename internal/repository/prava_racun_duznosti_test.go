package repository

import (
	"database/sql"
	"errors"
	"slices"
	"testing"
	"time"

	"gocop/internal/ledger"
	"gocop/internal/models"
)

// Račun kojem upravu daje samo dužnost (apply_potvrda_racun_duznosti.go).
// Imena su izmišljena.

// lozinkaIUkljucen su lozinka i uključenost računa na računalu c
func lozinkaIUkljucen(t *testing.T, c *cvor, u models.User) string {
	t.Helper()
	return stupacRacuna(t, c, u.ID, "password_hash") + "/" + stupacRacuna(t, c, u.ID, "is_active")
}

// Promjena računa koja čeka zbog dužnosti uprave čeka i na novom računalu koje
// sve primi odjednom, bez ponovnog pokretanja.
func TestPromjenaRacunaUpraveCekaINaNovomRacunalu(t *testing.T) {
	for ime, f := range map[string]func(*models.User){
		"lozinka":     func(u *models.User) { u.PasswordHash = "s-laptopa" },
		"isključenje": func(u *models.User) { u.IsActive = false },
	} {
		m, k, laptop, _ := mrezaSUpravom(t)
		u := noviRacun("ana.anic")
		u.PasswordHash = "prava"
		nuzno(t, m.racuni(k).CreateUser(&u, nil))
		d := upravaZa(u.ID)
		nuzno(t, m.racuni(k).AddDuty(&d))
		razmijeniKanalom(t, m.sva())
		m.izmijeniNa(t, laptop, u.ID, f)
		razmijeniKanalom(t, m.sva())
		novo := noviCvor(t, "novo-racunalo")
		uMrezu(t, novo, m.potpis.kljuc.Public)
		posaljiKanalom(t, k, novo, "")
		for _, kada := range []string{"odmah", "poslije pokretanja"} {
			if ima := lozinkaIUkljucen(t, novo, u); ima != "prava/1" || len(cekaju(t, novo)) != 1 {
				t.Errorf("%s, %s: na novom računalu %s, čeka %d", ime, kada, ima, len(cekaju(t, novo)))
			}
			pokreniIznova(t, novo)
		}
	}
}

// Dužnost uprave dodijeljena u uredu još čeka potvrdu, pa promjena računa s
// drugog računala vrijedi i ondje, prije odluke i kad se dužnost odbije.
func TestOdbijenaDuznostPustaPromjenuRacuna(t *testing.T) {
	m, k, laptop, ured := mrezaSUpravom(t)
	u := noviRacun("ana.anic")
	nuzno(t, m.racuni(k).CreateUser(&u, nil))
	razmijeniKanalom(t, m.sva())
	d := upravaZa(u.ID)
	nuzno(t, m.racuni(ured).AddDuty(&d))
	novaMilisekunda()
	nuzno(t, m.racuni(laptop).ChangePassword(u.ID, "nova"))
	razmijeniKanalom(t, []*cvor{laptop, ured})
	if ima := lozinkaIUkljucen(t, ured, u); ima != "nova/1" || len(cekaju(t, ured)) != 0 {
		t.Fatalf("u uredu prije odluke %s", ima)
	}
	razmijeniKanalom(t, m.sva())
	nuzno(t, OdbijPromjenuPrava(ctxRaz, k.db, k.rec, m.potpis, jedinaDuznostCeka(t, k, d), tkoOdlucuje))
	razmijeniKanalom(t, m.sva())
	for _, c := range m.sva() {
		if ima := lozinkaIUkljucen(t, c, u); ima != "nova/1" || len(cekaju(t, c)) != 0 {
			t.Errorf("%s: %s, čeka %d", c.ime, ima, len(cekaju(t, c)))
		}
	}
	nuzno(t, m.racuni(ured).ChangePassword(u.ID, "treca"))
}

// jedinaDuznostCeka je oznaka promjene dužnosti d koja čeka na računalu c
func jedinaDuznostCeka(t *testing.T, c *cvor, d models.Duty) string {
	t.Helper()
	for _, p := range cekaju(t, c) {
		if p.Zapis == d.ID.String() {
			return p.VersionID
		}
	}
	t.Fatalf("%s: dužnost ne čeka", c.ime)
	return ""
}

// Lozinka koju je račun dobio na računalu s ključem prije dužnosti uprave
// vrijedi svugdje i poslije nje, s koje god strane dužnost došla.
func TestVlastitaLozinkaVrijediUzNovuUpravu(t *testing.T) {
	for _, naKljucu := range []bool{true, false} {
		m, k, _, ured := mrezaSUpravom(t)
		u := noviRacun("ana.anic")
		nuzno(t, m.racuni(k).CreateUser(&u, nil))
		novaMilisekunda()
		nuzno(t, m.racuni(k).ChangePassword(u.ID, "nova"))
		razmijeniKanalom(t, m.sva())
		d := upravaZa(u.ID)
		if naKljucu {
			nuzno(t, m.racuni(k).AddDuty(&d))
		} else {
			nuzno(t, m.racuni(ured).AddDuty(&d))
			razmijeniKanalom(t, m.sva())
			nuzno(t, PotvrdiPromjenuPrava(ctxRaz, k.db, k.rec, m.potpis, jedinaDuznostCeka(t, k, d), tkoOdlucuje))
		}
		razmijeniKanalom(t, m.sva())
		for _, c := range m.sva() {
			if ima := lozinkaIUkljucen(t, c, u); ima != "nova/1" || len(cekaju(t, c)) != 0 {
				t.Errorf("dodijeljena na računalu s ključem %v, %s: %s, čeka %d", naKljucu, c.ime, ima, len(cekaju(t, c)))
			}
		}
	}
}

// Kad račun u povijesti nosi vrijeme koje još nije došlo, uprava se ne
// dodjeljuje: potpis računa ne bi stao na svoje mjesto, pa bi se vratila stara
// lozinka.
func TestDuznostUzRacunIspredSata(t *testing.T) {
	m, k, _, _ := mrezaSUpravom(t)
	u := noviRacun("ana.anic")
	nuzno(t, m.racuni(k).CreateUser(&u, nil))
	uzSat(30*time.Hour, func() { nuzno(t, m.racuni(k).ChangePassword(u.ID, "nova")) })
	d := upravaZa(u.ID)
	if err := m.racuni(k).AddDuty(&d); !errors.Is(err, ErrSatOdluke) {
		t.Errorf("dodjela: %v", err)
	}
	if ima := lozinkaIUkljucen(t, k, u); ima != "nova/1" || stoji(t, k, d) {
		t.Errorf("račun %s, dužnost stoji %v", ima, stoji(t, k, d))
	}
}

// Lozinka i isključenje s laptopa vrijede i kad računalo s ključem poslije
// njih dodijeli upravu, produlji je ili potvrdi, i na novom računalu.
func TestNovaUpravaNeVracaStaroNaRacunu(t *testing.T) {
	for ime, promjena := range map[string]struct {
		f    func(*models.User)
		zeli string
	}{
		"lozinka":     {func(u *models.User) { u.PasswordHash = "s-laptopa" }, "s-laptopa/1"},
		"isključenje": {func(u *models.User) { u.IsActive = false }, "h/0"},
	} {
		for nacin, dodijeli := range map[string]func(t *testing.T, m mrezaRacunala, k, ured *cvor, d models.Duty){
			"dodjela": func(t *testing.T, m mrezaRacunala, k, _ *cvor, d models.Duty) { nuzno(t, m.racuni(k).AddDuty(&d)) },
			"izmjena uloge": func(t *testing.T, m mrezaRacunala, k, _ *cvor, d models.Duty) {
				uloga := d.Role
				d.Role = models.RoleOperator
				nuzno(t, m.racuni(k).AddDuty(&d))
				novaMilisekunda()
				d.Role = uloga
				nuzno(t, m.racuni(k).UpdateDuty(&d))
			},
			"produljenje istekle": func(t *testing.T, m mrezaRacunala, k, _ *cvor, d models.Duty) {
				istek, sutra := time.Now().Add(-time.Hour), time.Now().AddDate(0, 0, 1)
				d.IsTemporary, d.ExpiresAt = true, &istek
				nuzno(t, m.racuni(k).AddDuty(&d))
				novaMilisekunda()
				nuzno(t, m.racuni(k).PostaviIstek(d.ID, &sutra))
			},
			"potvrda": func(t *testing.T, m mrezaRacunala, k, ured *cvor, d models.Duty) {
				nuzno(t, m.racuni(ured).AddDuty(&d))
				posaljiKanalom(t, ured, k, "")
				nuzno(t, PotvrdiPromjenuPrava(ctxRaz, k.db, k.rec, m.potpis, jedinaDuznostCeka(t, k, d), tkoOdlucuje))
			},
		} {
			m, k, laptop, ured := mrezaSUpravom(t)
			u := noviRacun("ana.anic")
			nuzno(t, m.racuni(k).CreateUser(&u, nil))
			razmijeniKanalom(t, m.sva())
			m.izmijeniNa(t, laptop, u.ID, promjena.f)
			razmijeniKanalom(t, m.sva())
			dodijeli(t, m, k, ured, upravaZa(u.ID))
			novo := noviCvor(t, "novo-racunalo")
			uMrezu(t, novo, m.potpis.kljuc.Public)
			posaljiKanalom(t, k, novo, "")
			razmijeniKanalom(t, m.sva())
			for _, c := range append(m.sva(), novo) {
				if ima := lozinkaIUkljucen(t, c, u); ima != promjena.zeli || len(cekaju(t, c)) != 0 {
					t.Errorf("%s, %s, %s: %s, čeka %d", ime, nacin, c.ime, ima, len(cekaju(t, c)))
				}
			}
		}
	}
}

// Dok za račun čeka promjena, uprava se ne dodjeljuje, a promjena ostaje na
// popisu. Kad se o njoj odluči, dodjela prođe.
func TestUpravaCekaOdlukuORacunu(t *testing.T) {
	m, k, laptop, _ := mrezaSUpravom(t)
	u := noviRacun("ana.anic")
	nuzno(t, m.racuni(k).CreateUser(&u, nil))
	razmijeniKanalom(t, m.sva())
	m.izmijeniNa(t, laptop, u.ID, func(u *models.User) { u.IsGlobalAdmin, u.PasswordHash = true, "s-laptopa" })
	posaljiKanalom(t, laptop, k, "")
	d := upravaZa(u.ID)
	if err := m.racuni(k).AddDuty(&d); !errors.Is(err, ErrRacunCekaPotvrdu) {
		t.Fatalf("dodjela: %v", err)
	}
	ceka := cekaju(t, k)
	if len(ceka) != 1 || stoji(t, k, d) {
		t.Fatalf("čeka %d, dužnost stoji %v", len(ceka), stoji(t, k, d))
	}
	nuzno(t, OdbijPromjenuPrava(ctxRaz, k.db, k.rec, m.potpis, ceka[0].VersionID, tkoOdlucuje))
	nuzno(t, m.racuni(k).AddDuty(&d))
	if ima := lozinkaIUkljucen(t, k, u); ima != "h/1" || !stoji(t, k, d) {
		t.Errorf("poslije odbijanja %s, dužnost stoji %v", ima, stoji(t, k, d))
	}
}

// Računu na laptopu ne prolazi izmjena s istim korisničkim imenom kakvo ondje
// ima drugi račun. Opoziv njegove uprave ipak prođe, primljen i upisan ondje.
func TestOpozivUpraveUzRacunKojiNeProlazi(t *testing.T) {
	for _, naLaptopu := range []bool{false, true} {
		m, k, laptop, _ := mrezaSUpravom(t)
		u := noviRacun("ana.anic")
		nuzno(t, m.racuni(k).CreateUser(&u, nil))
		d := upravaZa(u.ID)
		nuzno(t, m.racuni(k).AddDuty(&d))
		razmijeniKanalom(t, m.sva())
		drugi := noviRacun("ana.novo")
		nuzno(t, m.racuni(laptop).CreateUser(&drugi, nil))
		m.izmijeniNa(t, k, u.ID, func(u *models.User) { u.Username = "ana.novo" })
		primiNepotpuno(t, k, laptop)
		if naLaptopu {
			nuzno(t, m.racuni(laptop).RevokeDuty(d.ID))
		} else {
			nuzno(t, m.racuni(k).RevokeDuty(d.ID))
			primiNepotpuno(t, k, laptop)
		}
		if stoji(t, laptop, d) || lozinkaIUkljucen(t, laptop, u) != "h/1" {
			t.Errorf("na laptopu %v: uprava stoji %v, račun %s", naLaptopu, stoji(t, laptop, d), lozinkaIUkljucen(t, laptop, u))
		}
	}
}

// primiNepotpuno šalje sve s a na b; nedovršene verzije ne zaustavljaju test
func primiNepotpuno(t *testing.T, a, b *cvor) {
	t.Helper()
	granica, err := b.rec.Frontier(ctxRaz)
	nuzno(t, err)
	verzije, err := a.rec.Delta(ctxRaz, granica, func(kanal string) bool { return kanal == "" }, 0)
	nuzno(t, err)
	_, err = b.rec.Apply(ctxRaz, verzije)
	nuzno(t, err)
	var nedovrseno *greskaNedovrsenih
	if err := ApplyVersions(ctxRaz, b.db, b.rec, verzije); err != nil && !errors.As(err, &nedovrseno) {
		t.Fatal(err)
	}
}

// Nepotvrđeno brisanje računa uprave čeka i na novom računalu, stigla dužnost
// zajedno s njim ili poslije. Kad se uprava opozove, brisanje vrijedi svugdje.
func TestBrisanjeRacunaUpraveCekaINaNovomRacunalu(t *testing.T) {
	for _, odvojeno := range []bool{false, true} {
		m, k, laptop, _ := mrezaSUpravom(t)
		u := noviRacun("ana.anic")
		nuzno(t, m.racuni(k).CreateUser(&u, nil))
		d := upravaZa(u.ID)
		nuzno(t, m.racuni(k).AddDuty(&d))
		razmijeniKanalom(t, m.sva())
		novaMilisekunda()
		nuzno(t, m.racuni(laptop).DeleteUser(u.ID))
		razmijeniKanalom(t, m.sva())
		novo := noviCvor(t, "novo-racunalo")
		uMrezu(t, novo, m.potpis.kljuc.Public)
		if odvojeno {
			verzije, err := k.rec.Delta(ctxRaz, nil, func(kanal string) bool { return kanal == "" }, 0)
			nuzno(t, err)
			bez := slices.DeleteFunc(verzije, func(v ledger.Version) bool { return v.Entity == EntityDuties })
			primi(t, novo, bez)
			if brojRedaka(t, novo.db, `SELECT COUNT(*) FROM users WHERE id = ?`, u.ID.String()) != 0 {
				t.Fatal("bez dužnosti brisanje ne čeka")
			}
			sve, err := k.rec.Delta(ctxRaz, nil, func(kanal string) bool { return kanal == "" }, 0)
			nuzno(t, err)
			primi(t, novo, slices.DeleteFunc(sve, func(v ledger.Version) bool { return v.Entity != EntityDuties }))
		} else {
			posaljiKanalom(t, k, novo, "")
		}
		for _, kada := range []string{"odmah", "poslije pokretanja"} {
			if ima := lozinkaIUkljucen(t, novo, u); ima != "h/1" || !stoji(t, novo, d) || len(cekaju(t, novo)) != len(cekaju(t, k)) {
				t.Errorf("odvojeno %v, %s: račun %q, uprava %v, čeka %d, na računalu s ključem %d", odvojeno, kada, ima, stoji(t, novo, d), len(cekaju(t, novo)), len(cekaju(t, k)))
			}
			pokreniIznova(t, novo)
		}
	}
}

// Kad dužnost uprave nestane s područjem, račun se odmah ponovno izračuna:
// ishod je isti kao poslije pokretanja.
func TestUpravaMaknutaSPodrucjem(t *testing.T) {
	m, k, laptop, ured := mrezaSUpravom(t)
	u := noviRacun("ana.anic")
	nuzno(t, m.racuni(k).CreateUser(&u, nil))
	org := NewOrgRepository(k.db, k.rec)
	nuzno(t, org.SaveArea(ctxRaz, &models.Area{ID: 977, SectorID: "B", Name: "Probno područje"}))
	razmijeniKanalom(t, m.sva())
	d := upravaZa(u.ID)
	podrucje := 977
	d.AreaID = &podrucje
	nuzno(t, m.racuni(k).AddDuty(&d))
	posaljiKanalom(t, k, ured, "")
	// laptop za dužnost još ne zna
	nuzno(t, NewOrgRepository(laptop.db, laptop.rec).DeleteArea(ctxRaz, podrucje))
	m.izmijeniNa(t, laptop, u.ID, func(u *models.User) { u.PasswordHash = "s-laptopa" })
	posaljiKanalom(t, laptop, ured, "")
	odmah := lozinkaIUkljucen(t, ured, u)
	pokreniIznova(t, ured)
	if poslije := lozinkaIUkljucen(t, ured, u); odmah != poslije || stoji(t, ured, d) {
		t.Errorf("odmah %s, poslije pokretanja %s, uprava stoji %v", odmah, poslije, stoji(t, ured, d))
	}
}

// stoji: dužnost d na računalu c vrijedi
func stoji(t *testing.T, c *cvor, d models.Duty) bool {
	t.Helper()
	return brojRedaka(t, c.db, `SELECT COUNT(*) FROM duties WHERE id = ? AND is_active = 1`, d.ID.String()) == 1
}

// Račun je obrisan na laptopu, a prije toga je na računalu s ključem dobio
// upravu, izgubio je i dobio drugu. Primanje svega odjednom završi, a ishod je
// isti kao poslije pokretanja.
func TestObrisanRacunUzDvijeUprave(t *testing.T) {
	m, k, laptop, ured := mrezaSUpravom(t)
	u := noviRacun("ana.anic")
	nuzno(t, m.racuni(k).CreateUser(&u, nil))
	razmijeniKanalom(t, m.sva())
	prva, druga := upravaZa(u.ID), upravaZa(u.ID)
	nuzno(t, m.racuni(k).AddDuty(&prva))
	novaMilisekunda()
	nuzno(t, m.racuni(k).RevokeDuty(prva.ID))
	novaMilisekunda()
	nuzno(t, m.racuni(k).AddDuty(&druga))
	novaMilisekunda()
	nuzno(t, m.racuni(laptop).DeleteUser(u.ID))
	posaljiKanalom(t, laptop, k, "")
	novo := noviCvor(t, "novo-racunalo")
	uMrezu(t, novo, m.potpis.kljuc.Public)
	posaljiKanalom(t, k, novo, "")
	razmijeniKanalom(t, m.sva())
	for _, c := range []*cvor{k, ured, novo} {
		for _, kada := range []string{"odmah", "poslije pokretanja"} {
			if ima := lozinkaIUkljucen(t, c, u); ima != "h/1" || !stoji(t, c, druga) || len(cekaju(t, c)) != 1 {
				t.Errorf("%s, %s: %q, uprava %v, čeka %d", c.ime, kada, ima, stoji(t, c, druga), len(cekaju(t, c)))
			}
			pokreniIznova(t, c)
		}
	}
}

// Uprava potvrđena računu koji je u međuvremenu obrisan ne vraća ga, ni kad na
// računalu s ključem stoji isključen jer je nekome dodijelio dužnost.
func TestUpravaNeVracaObrisanRacun(t *testing.T) {
	for _, dodijelio := range []bool{false, true} {
		m, k, laptop, ured := mrezaSUpravom(t)
		u, drugi := noviRacun("ana.anic"), noviRacun("mato.matic")
		nuzno(t, m.racuni(k).CreateUser(&u, nil))
		nuzno(t, m.racuni(k).CreateUser(&drugi, nil))
		razmijeniKanalom(t, m.sva())
		if dodijelio {
			njegova := upravaZa(drugi.ID)
			njegova.Role, njegova.AssignedBy = models.RoleOperator, &u.ID
			nuzno(t, m.racuni(k).AddDuty(&njegova)) // laptop za nju još ne zna, inače ondje račun ne bi mogao obrisati
			posaljiKanalom(t, k, ured, "")
		}
		d := upravaZa(u.ID)
		nuzno(t, m.racuni(ured).AddDuty(&d))
		nuzno(t, m.racuni(laptop).DeleteUser(u.ID))
		posaljiKanalom(t, laptop, k, "")
		posaljiKanalom(t, ured, k, "")
		prije := lozinkaIUkljucen(t, k, u)
		if dodijelio != (prije == "h/0") {
			t.Fatalf("dodijelio %v: prije potvrde %q", dodijelio, prije)
		}
		nuzno(t, PotvrdiPromjenuPrava(ctxRaz, k.db, k.rec, m.potpis, jedinaDuznostCeka(t, k, d), tkoOdlucuje))
		posaljiKanalom(t, k, ured, "")
		primiNepotpuno(t, k, laptop) // dužnost koju je dodijelio obrisani račun ondje ne prolazi
		for _, c := range m.sva() {
			if c != laptop || !dodijelio {
				pokreniIznova(t, c)
			}
			if ima := lozinkaIUkljucen(t, c, u); ima != "/" && ima != "h/0" || len(cekaju(t, c)) != 0 {
				t.Errorf("dodijelio %v, %s: %q, čeka %d", dodijelio, c.ime, ima, len(cekaju(t, c)))
			}
		}
	}
}

// Ured dodijeli upravu, a lozinka i isključenje računa već vrijede: dodjela ih
// ne dira, ni dok čeka potvrdu ni poslije nje
func TestDodjelaUUreduNeVracaStaro(t *testing.T) {
	m, k, laptop, ured := mrezaSUpravom(t)
	u := noviRacun("ana.anic")
	nuzno(t, m.racuni(k).CreateUser(&u, nil))
	razmijeniKanalom(t, m.sva())
	m.izmijeniNa(t, laptop, u.ID, func(u *models.User) { u.PasswordHash, u.IsActive = "nova", false })
	razmijeniKanalom(t, m.sva())
	d := upravaZa(u.ID)
	nuzno(t, m.racuni(ured).AddDuty(&d))
	if ima := lozinkaIUkljucen(t, ured, u); ima != "nova/0" {
		t.Errorf("u uredu poslije dodjele %s", ima)
	}
	razmijeniKanalom(t, m.sva())
	nuzno(t, PotvrdiPromjenuPrava(ctxRaz, k.db, k.rec, m.potpis, jedinaDuznostCeka(t, k, d), tkoOdlucuje))
	razmijeniKanalom(t, m.sva())
	for _, c := range m.sva() {
		if ima := lozinkaIUkljucen(t, c, u); ima != "nova/0" || len(cekaju(t, c)) != 0 {
			t.Errorf("%s: %s, čeka %d", c.ime, ima, len(cekaju(t, c)))
		}
	}
}

// Kad se obrisano područje vrati, s njim i uprava, račun ostaje isključen
func TestVracenoPodrucjeNeUkljucujeRacun(t *testing.T) {
	m, k, laptop, _ := mrezaSUpravom(t)
	u := noviRacun("ana.anic")
	nuzno(t, m.racuni(k).CreateUser(&u, nil))
	podrucje := models.Area{ID: 977, SectorID: "B", Name: "Probno područje"}
	org := NewOrgRepository(k.db, k.rec)
	nuzno(t, org.SaveArea(ctxRaz, &podrucje))
	razmijeniKanalom(t, m.sva())
	d := upravaZa(u.ID)
	d.AreaID = &podrucje.ID
	nuzno(t, m.racuni(k).AddDuty(&d))
	nuzno(t, NewOrgRepository(laptop.db, laptop.rec).DeleteArea(ctxRaz, podrucje.ID))
	posaljiKanalom(t, laptop, k, "")
	if stoji(t, k, d) {
		t.Fatal("uprava stoji i bez područja")
	}
	m.izmijeniNa(t, k, u.ID, func(u *models.User) { u.IsActive = false })
	nuzno(t, org.SaveArea(ctxRaz, &podrucje))
	razmijeniKanalom(t, m.sva())
	for _, c := range m.sva() {
		if ima := lozinkaIUkljucen(t, c, u); ima != "h/0" || !stoji(t, c, d) || len(cekaju(t, c)) != 0 {
			t.Errorf("%s: %s, uprava %v, čeka %d", c.ime, ima, stoji(t, c, d), len(cekaju(t, c)))
		}
	}
}

// Novo računalo najprije dobije ono što je o računu napisao laptop: zastavicu,
// koja čeka potvrdu, i običnu dužnost. Kad poslije stigne i sam račun, s njim
// je i dužnost, bez ponovnog pokretanja.
func TestDuznostStiglaPrijeRacunaKojiCeka(t *testing.T) {
	m, k, laptop, _ := mrezaSUpravom(t)
	u := noviRacun("ana.anic")
	nuzno(t, m.racuni(k).CreateUser(&u, nil))
	razmijeniKanalom(t, m.sva())
	m.izmijeniNa(t, laptop, u.ID, func(u *models.User) { u.IsGlobalAdmin = true })
	d := upravaZa(u.ID)
	d.Role = models.RoleGuest
	nuzno(t, m.racuni(laptop).AddDuty(&d))
	razmijeniKanalom(t, m.sva())
	sve, err := k.rec.Since(ctxRaz, "", 0)
	nuzno(t, err)
	novo := noviCvor(t, "novo-racunalo")
	uMrezu(t, novo, m.potpis.kljuc.Public)
	racun := func(v ledger.Version) bool { return v.Entity == EntityUsers && v.NodeID != laptop.ime }
	primi(t, novo, slices.DeleteFunc(slices.Clone(sve), racun))
	if stoji(t, novo, d) {
		t.Fatal("dužnost stoji prije računa")
	}
	primi(t, novo, slices.DeleteFunc(slices.Clone(sve), func(v ledger.Version) bool { return !racun(v) }))
	for _, kada := range []string{"odmah", "poslije pokretanja"} {
		if !stoji(t, novo, d) || len(cekaju(t, novo)) != 1 || stupacRacuna(t, novo, u.ID, "is_global_admin") != "0" {
			t.Errorf("%s: dužnost stoji %v, čeka %d", kada, stoji(t, novo, d), len(cekaju(t, novo)))
		}
		pokreniIznova(t, novo)
	}
}

// Greške baze pri usklađivanju računa s dužnostima se javljaju, pa se izmjena
// koja ih je izazvala ne spremi.
func TestRacunDuznostiGreskeBaze(t *testing.T) {
	m, k, _, _ := mrezaSUpravom(t)
	u := noviRacun("ana.anic")
	nuzno(t, m.racuni(k).CreateUser(&u, nil))
	d := upravaZa(u.ID)
	nuzno(t, m.racuni(k).AddDuty(&d))
	id := u.ID.String()
	greske := func(sto string, radnje map[string]func(tx *sql.Tx) error) {
		t.Helper()
		for ime, f := range radnje {
			if err := uTransakciji(t, k, func(tx *sql.Tx) error {
				_, err := tx.ExecContext(ctxRaz, sto)
				nuzno(t, err)
				return f(tx)
			}); err == nil {
				t.Errorf("%s, %s: greška nije javljena", sto, ime)
			}
		}
	}
	greske(`DROP TABLE record_versions`, map[string]func(tx *sql.Tx) error{
		"računi dužnosti": func(tx *sql.Tx) error { return obnoviRacuneDuznosti(ctxRaz, tx, d.ID.String()) },
		"prije promjene":  func(tx *sql.Tx) error { return procitajPrije(ctxRaz, tx, m.potpis, id).err },
		"usklađivanje": func(tx *sql.Tx) error {
			return uskladiRacuneDuznosti(ctxRaz, tx, k.rec, m.potpis, d.ID.String(), racunPrije{})
		},
		"greška od prije": func(tx *sql.Tx) error {
			return uskladiRacuneDuznosti(ctxRaz, tx, k.rec, m.potpis, "", procitajPrije(ctxRaz, tx, m.potpis, id))
		},
	})
	greske(`ALTER TABLE users RENAME TO racuni`, map[string]func(tx *sql.Tx) error{
		"račun dužnosti": func(tx *sql.Tx) error { return obnoviRacuneDuznosti(ctxRaz, tx, d.ID.String()) },
	})
	greske(`DROP TABLE duties`, map[string]func(tx *sql.Tx) error{
		"dužnost s površine": func(tx *sql.Tx) error { return procitajPrijeDuznosti(ctxRaz, tx, m.potpis, d.ID.String()).err },
	})
	// prava kakva nijedna verzija nema ne mogu se potpisati
	if err := uTransakciji(t, k, func(tx *sql.Tx) error {
		_, err := zaPotpisUzUpravu(ctxRaz, tx, racunPrije{id: id, prava: "nema takvih"})
		return err
	}); !errors.Is(err, errNemaPrava) {
		t.Errorf("potpis prava kojih nema: %v", err)
	}
}
