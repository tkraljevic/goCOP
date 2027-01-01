package repository

// Opozvana dužnost ostaje opozvana (apply_duznost_opoziv.go), kojim god redom
// izmjene stigle s drugih računala. Imena su izmišljena.

import (
	"slices"
	"testing"
	"time"

	"github.com/google/uuid"

	"gocop/internal/ledger"
	"gocop/internal/models"
)

// obicnaZa je dužnost bez uprave organizacije za račun
func obicnaZa(korisnik uuid.UUID) models.Duty {
	sektor := "B"
	return models.Duty{ID: uuid.New(), UserID: korisnik, Title: "Rukovoditelj sektora", Role: models.RoleSectorLeader,
		ScopeType: models.ScopeSector, SectorID: &sektor, IsActive: true, CreatedAt: time.Now()}
}

// uObrani je ista dužnost koja traje dok traje obrana
func uObrani(d models.Duty) models.Duty {
	d.IsTemporary, d.IsticeSObranom, d.Reason = true, true, "ispomoć"
	return d
}

// vrijediNa: dužnost na računalu c nije opozvana
func vrijediNa(t *testing.T, c *cvor, id uuid.UUID) bool {
	t.Helper()
	return brojRedaka(t, c.db, `SELECT COUNT(*) FROM duties WHERE id = ? AND is_active = 1`, id.String()) == 1
}

// opozvanaSvugdje: dužnost je na svakom računalu mreže, i opozvana je
func (m mrezaRacunala) opozvanaSvugdje(t *testing.T, kada string, id uuid.UUID) {
	t.Helper()
	opozvanaNa(t, kada, id, m.sva()...)
}

// opozvanaNa je opozvanaSvugdje za nabrojana računala
func opozvanaNa(t *testing.T, kada string, id uuid.UUID, racunala ...*cvor) {
	t.Helper()
	for _, c := range racunala {
		if !duznostUPovrsini(t, c, id) || vrijediNa(t, c, id) {
			t.Errorf("%s, %s: dužnost vrijedi (na površini: %v)", kada, c.ime, duznostUPovrsini(t, c, id))
		}
	}
}

// Jedno računalo opozove dužnost, a drugo prije razmjene s istom dužnosti
// napravi nešto drugo: opoziv vrijedi svugdje, i poslije ponovnog pokretanja.
func TestOpozivObicneDuznostiJeKonacan(t *testing.T) {
	drugo := map[string]func(t *testing.T, r *UserRepository, d models.Duty){
		"preračun isteka": func(t *testing.T, r *UserRepository, d models.Duty) {
			kraj := time.Now().Add(48 * time.Hour)
			nuzno(t, r.PostaviIstek(d.ID, &kraj))
		},
		"nova glavna dužnost": func(t *testing.T, r *UserRepository, d models.Duty) {
			nova := obicnaZa(d.UserID)
			nova.IsPrimary = true
			nuzno(t, r.AddDuty(&nova))
		},
		"izmjena naziva": func(t *testing.T, r *UserRepository, d models.Duty) {
			d.Title = "Zamjenik"
			nuzno(t, r.UpdateDuty(&d))
		},
	}
	for ime, izmijeni := range drugo {
		for _, prvoOpoziv := range []bool{true, false} {
			for _, kljucOpoziva := range []bool{true, false} {
				t.Run(ime, func(t *testing.T) {
					m := novaMreza(t, laptopMreze, treceRacunalo)
					u := noviRacun("aanic")
					d := uObrani(obicnaZa(u.ID))
					d.IsPrimary = true
					nuzno(t, m.racuni(m.kljucem).CreateUser(&u, nil))
					nuzno(t, m.racuni(m.kljucem).AddDuty(&d))
					m.razmijeniSve(t)

					opoziva, mijenja := m.kljucem, m.ostala[0]
					if !kljucOpoziva {
						opoziva, mijenja = m.ostala[0], m.ostala[1]
					}
					radnje := []func(){
						func() { nuzno(t, m.racuni(opoziva).RevokeDuty(d.ID)) },
						func() { izmijeni(t, m.racuni(mijenja), d) },
					}
					if !prvoOpoziv {
						radnje[0], radnje[1] = radnje[1], radnje[0]
					}
					for _, f := range radnje {
						novaMilisekunda()
						f()
					}
					m.razmijeniSve(t)
					m.opozvanaSvugdje(t, "nakon razmjene", d.ID)
					m.pokreni(t)
					m.opozvanaSvugdje(t, "nakon pokretanja", d.ID)
				})
			}
		}
	}
}

// upravaSRokom je privremena dužnost uprave za račun, do zadanog dana
func upravaSRokom(korisnik uuid.UUID, rok time.Time) models.Duty {
	d := upravaZa(korisnik)
	d.IsTemporary, d.Reason, d.Rok, d.ExpiresAt = true, "zamjena", &rok, &rok
	return d
}

// opozivCekaNa: na računalu s ključem mreže čeka samo opoziv, a u uredu dužnost
// dotad vrijedi. Vraća ono što čeka.
func (m mrezaRacunala) opozivCekaNa(t *testing.T, laptop, ured *cvor, id uuid.UUID) PromjenaPrava {
	t.Helper()
	cc := cekaju(t, m.kljucem)
	if len(cc) != 1 || cc[0].Zapis != id.String() || cc[0].Promjene != opisOduzetaDuznost+models.RoleGlobalAdmin.Label() || !cc[0].Potvrdiva {
		t.Fatalf("na popisu %+v, a treba samo opoziv", cc)
	}
	if vrijediNa(t, laptop, id) || !vrijediNa(t, ured, id) || !vrijediNa(t, m.kljucem, id) {
		t.Errorf("prije odluke vrijedi: gdje je opozvana %v, u uredu %v, uz ključ %v; a treba samo zadnja dva",
			vrijediNa(t, laptop, id), vrijediNa(t, ured, id), vrijediNa(t, m.kljucem, id))
	}
	return cc[0]
}

// Opoziv uprave s drugog računala čeka potpis i ne nestane kad je ista dužnost
// istodobno promijenjena uz ključ mreže: produžena, produžena nakon isteka ili
// podignuta na upravu tek poslije opoziva. Potvrda ga provede na svima, a
// odbijanje vrati dužnost i na računalo na kojem je opozvana.
func TestOpozivUpraveCekaUzDruguPromjenu(t *testing.T) {
	sutra, jucer := time.Now().Add(24*time.Hour).UTC().Truncate(time.Second), time.Now().Add(-24*time.Hour).UTC().Truncate(time.Second)
	poslije := sutra.Add(72 * time.Hour)
	produzi := func(d *models.Duty) { d.Rok, d.ExpiresAt = &poslije, &poslije }
	for ime, s := range map[string]struct {
		d            func(uuid.UUID) models.Duty
		promijeni    func(*models.Duty)
		prvoPromjena bool
	}{
		"promijenjen rok": {func(u uuid.UUID) models.Duty { return upravaSRokom(u, sutra) }, produzi, false},
		"rok prije toga":  {func(u uuid.UUID) models.Duty { return upravaSRokom(u, sutra) }, produzi, true},
		"istekla":         {func(u uuid.UUID) models.Duty { return upravaSRokom(u, jucer) }, produzi, false},
		"podignuta na upravu": {func(u uuid.UUID) models.Duty {
			d := upravaZa(u)
			d.Role = models.RoleOperator
			return d
		}, func(d *models.Duty) { d.Role = models.RoleGlobalAdmin }, false},
	} {
		for odluka, provedi := range map[string]bool{"potvrdi": true, "odbij": false} {
			t.Run(ime+"/"+odluka, func(t *testing.T) {
				m, k, laptop, ured := mrezaSUpravom(t)
				u := noviRacun("iva.ivic")
				d := s.d(u.ID)
				nuzno(t, m.racuni(k).CreateUser(&u, nil))
				nuzno(t, m.racuni(k).AddDuty(&d))
				razmijeniKanalom(t, m.sva())
				radnje := []func(){
					func() { nuzno(t, m.racuni(laptop).RevokeDuty(d.ID)) },
					func() {
						nova := d
						s.promijeni(&nova)
						nuzno(t, m.racuni(k).UpdateDuty(&nova))
					},
				}
				if s.prvoPromjena {
					radnje[0], radnje[1] = radnje[1], radnje[0]
				}
				for _, f := range radnje {
					novaMilisekunda()
					f()
				}
				novaMilisekunda()
				razmijeniKanalom(t, m.sva())
				m.opozivCekaNa(t, laptop, ured, d.ID)
				m.pokreni(t)
				p := m.opozivCekaNa(t, laptop, ured, d.ID)
				if provedi {
					m.potvrdiSve(t)
				} else {
					novaSekunda()
					nuzno(t, OdbijPromjenuPrava(ctxRaz, k.db, k.rec, m.potpis, p.VersionID, tkoOdlucuje))
				}
				for _, kada := range []string{"nakon odluke", "nakon pokretanja"} {
					razmijeniKanalom(t, m.sva())
					for _, c := range m.sva() {
						if ima := vrijediNa(t, c, d.ID); ima == provedi || len(cekaju(t, c)) != 0 {
							t.Errorf("%s, %s: vrijedi %v, čeka %+v", kada, c.ime, ima, cekaju(t, c))
						}
					}
					m.pokreni(t)
				}
				if provedi {
					return
				}
				// kasniji opoziv opet čeka
				novaSekunda()
				nuzno(t, m.racuni(laptop).RevokeDuty(d.ID))
				razmijeniKanalom(t, m.sva())
				m.opozivCekaNa(t, laptop, ured, d.ID)
				m.potvrdiSve(t)
				razmijeniKanalom(t, m.sva())
				m.opozvanaSvugdje(t, "nakon drugog opoziva", d.ID)
			})
		}
	}
}

// Produženje koje je računalo s ključem mreže odbilo ne vrijedi ni kad se istek
// poslije preračuna, na njemu ili drugdje. O preračunu nema tko odlučiti, pa na
// popis ne dolazi.
func TestOdbijenoProduzenjeUzPreracun(t *testing.T) {
	m, k, laptop, _ := mrezaSUpravom(t)
	u := noviRacun("iva.ivic")
	rok := time.Now().Add(24 * time.Hour).UTC().Truncate(time.Second)
	kraj, produzen := rok.Add(-time.Hour), rok.Add(72*time.Hour)
	d := upravaSRokom(u.ID, rok)
	d.IsticeSObranom = true
	nuzno(t, m.racuni(k).CreateUser(&u, nil))
	nuzno(t, m.racuni(k).AddDuty(&d))
	razmijeniKanalom(t, m.sva())
	nova := d
	nova.Rok, nova.ExpiresAt = &produzen, &kraj
	nuzno(t, m.racuni(laptop).UpdateDuty(&nova))
	razmijeniKanalom(t, m.sva())
	cc := cekaju(t, k)
	if len(cc) != 1 {
		t.Fatalf("na popisu %+v, a treba produženje", cc)
	}
	nuzno(t, OdbijPromjenuPrava(ctxRaz, k.db, k.rec, m.potpis, cc[0].VersionID, tkoOdlucuje))
	razmijeniKanalom(t, m.sva())
	for _, c := range m.sva() {
		prije := brojVerzijaUKnjizi(t, c)
		nuzno(t, m.racuni(c).PostaviIstek(d.ID, &kraj))
		if n := brojVerzijaUKnjizi(t, c); n != prije {
			t.Errorf("%s: preračun je u knjigu upisao %d verzija", c.ime, n-prije)
		}
	}
	for _, kada := range []string{"nakon odluke", "nakon pokretanja"} {
		for _, c := range m.sva() {
			ima, err := m.racuni(c).GetDuty(d.ID)
			nuzno(t, err)
			if ima.Rok == nil || !ima.Rok.Equal(rok) || ima.ExpiresAt == nil || !ima.ExpiresAt.Equal(kraj) || len(cekaju(t, c)) != 0 {
				t.Errorf("%s, %s: rok %v, istek %v, čeka %+v", kada, c.ime, ima.Rok, ima.ExpiresAt, cekaju(t, c))
			}
		}
		razmijeniKanalom(t, m.sva())
		m.pokreni(t)
	}
}

// Opoziv uprave odmah mijenja i račun, na svim računalima i bez ponovnog pokretanja:
// lozinka koja je čekala odbijena je, a lozinka postavljena poslije toga u uredu
// vrijedi svugdje i ne čeka.
func TestRacunPratiOpozivUprave(t *testing.T) {
	m, k, laptop, ured := mrezaSUpravom(t)
	u := noviRacun("iva.ivic")
	u.PasswordHash = "stara"
	d := upravaZa(u.ID)
	nuzno(t, m.racuni(k).CreateUser(&u, nil))
	nuzno(t, m.racuni(k).AddDuty(&d))
	razmijeniKanalom(t, m.sva())
	m.izmijeniNa(t, ured, u.ID, func(u *models.User) { u.PasswordHash = "iz-ureda" })
	nuzno(t, m.racuni(laptop).RevokeDuty(d.ID))
	razmijeniKanalom(t, m.sva())
	nuzno(t, PotvrdiPromjenuPrava(ctxRaz, k.db, k.rec, m.potpis, jedinaDuznostCeka(t, k, d), tkoOdlucuje))
	razmijeniKanalom(t, m.sva())
	opozvanaNa(t, "nakon potvrde", d.ID, m.sva()...)
	m.stupciSvugdje(t, "nakon potvrde", u, map[string]string{"password_hash": "stara", "is_active": "1"})
	m.izmijeniNa(t, ured, u.ID, func(u *models.User) { u.PasswordHash = "nova" })
	razmijeniKanalom(t, m.sva())
	m.stupciSvugdje(t, "nakon nove lozinke", u, map[string]string{"password_hash": "nova", "is_active": "1"})
	for _, c := range m.sva() {
		if cc := cekaju(t, c); len(cc) != 0 {
			t.Errorf("%s: čeka %+v", c.ime, cc)
		}
	}
}

// Opoziv ostaje u knjizi i kad se ona sažme, pa zakašnjeli zapis s računala koje za
// opoziv nije znalo ne vrati dužnost.
func TestOpozivOstajeNakonSazimanja(t *testing.T) {
	m := novaMreza(t, laptopMreze, treceRacunalo)
	k, laptop, ured := m.kljucem, m.ostala[0], m.ostala[1]
	u := noviRacun("iva.ivic")
	d := obicnaZa(u.ID)
	nuzno(t, m.racuni(k).CreateUser(&u, nil))
	nuzno(t, m.racuni(k).AddDuty(&d))
	razmijeniKanalom(t, m.sva())
	novaMilisekunda()
	nuzno(t, m.racuni(k).RevokeDuty(d.ID))
	novaMilisekunda()
	nova := d
	nova.Title = "Zamjenik"
	nuzno(t, m.racuni(ured).UpdateDuty(&nova))
	razmijeniKanalom(t, []*cvor{k, ured})
	opozvanaNa(t, "prije sažimanja", d.ID, k, ured)
	for _, c := range []*cvor{k, ured} {
		_, err := SazmiKnjigu(ctxRaz, c.db, c.rec, time.Now().Add(time.Hour))
		nuzno(t, err)
	}
	novaMilisekunda()
	nova.Title = "Rukovoditelj"
	nuzno(t, m.racuni(laptop).UpdateDuty(&nova))
	razmijeniKanalom(t, m.sva())
	m.opozvanaSvugdje(t, "nakon sažimanja", d.ID)
	m.pokreni(t)
	m.opozvanaSvugdje(t, "nakon pokretanja", d.ID)
}

// Produženje odbijeno uz ključ mreže na računalu s ranijim programom, kojem i zapis
// i odluka nose izračunat istek, ostaje odbijeno, i kad se istek poslije promijeni.
func TestOdbijenoNaRanijemProgramuOstajeOdbijeno(t *testing.T) {
	m, k, laptop, _ := mrezaSUpravom(t)
	u := noviRacun("iva.ivic")
	rok := time.Now().Add(24 * time.Hour).UTC().Truncate(time.Second)
	kraj, produzen := rok.Add(-time.Hour), rok.Add(72*time.Hour)
	d := upravaSRokom(u.ID, rok)
	d.IsticeSObranom = true
	nuzno(t, m.racuni(k).CreateUser(&u, nil))
	nuzno(t, m.racuni(k).AddDuty(&d))
	razmijeniKanalom(t, m.sva())
	nova := d
	nova.Rok, nova.ExpiresAt = &produzen, &produzen
	nuzno(t, m.racuni(laptop).UpdateDuty(&nova))
	razmijeniKanalom(t, m.sva())
	nuzno(t, OdbijPromjenuPrava(ctxRaz, k.db, k.rec, m.potpis, jedinaDuznostCeka(t, k, d), tkoOdlucuje))
	// raniji program isto produženje napiše opet, s preračunatim istekom
	novaMilisekunda()
	ranije := verzijaZa(t, EntityDuties, d.ID.String(), noviVid(t), nova)
	nova.ExpiresAt = &kraj
	ranije.Payload = verzijaZa(t, EntityDuties, d.ID.String(), ranije.VersionID, nova).Payload
	primi(t, k, []ledger.Version{ranije})
	razmijeniKanalom(t, m.sva())
	for _, c := range m.sva() {
		ima, err := m.racuni(c).GetDuty(d.ID)
		nuzno(t, err)
		if ima.Rok == nil || !ima.Rok.Equal(rok) || len(cekaju(t, c)) != 0 {
			t.Errorf("%s: rok %v, a odbijeno je produženje; čeka %+v", c.ime, ima.Rok, cekaju(t, c))
		}
	}
}

// Povijest zaduženja poslije opoziva ne pokazuje da je dužnost vrijedila, ni po
// zapisima koje je poslije napisalo računalo koje za opoziv nije znalo
func TestPovijestZaduzenjaNakonOpoziva(t *testing.T) {
	m := novaMreza(t, laptopMreze)
	k, laptop := m.kljucem, m.ostala[0]
	u := noviRacun("iva.ivic")
	d, druga := obicnaZa(u.ID), obicnaZa(u.ID)
	nuzno(t, m.racuni(k).CreateUser(&u, nil))
	nuzno(t, m.racuni(k).AddDuty(&d))
	nuzno(t, m.racuni(k).AddDuty(&druga))
	razmijeniKanalom(t, m.sva())
	novaMilisekunda()
	nuzno(t, m.racuni(k).RevokeDuty(d.ID))
	for _, naziv := range []string{"Zamjenik", "Rukovoditelj", "Voditelj"} {
		novaMilisekunda()
		nova := d
		nova.Title = naziv
		nuzno(t, m.racuni(laptop).UpdateDuty(&nova))
	}
	razmijeniKanalom(t, m.sva())
	for _, c := range m.sva() {
		povijest, err := m.racuni(c).PovijestZaduzenja(u.ID)
		nuzno(t, err)
		var vrijedi []bool
		for _, v := range povijest {
			if v.ID == d.ID {
				vrijedi = append(vrijedi, v.IsActive)
			} else if !v.IsActive {
				t.Errorf("%s: druga dužnost u povijesti ne vrijedi", c.ime)
			}
		}
		if !slices.Equal(vrijedi, []bool{true, false, false, false, false}) {
			t.Errorf("%s: kroz povijest vrijedi %v", c.ime, vrijedi)
		}
	}
	uBazi(t, k, `DROP TABLE prava_vlastite`)
	if _, err := m.racuni(k).PovijestZaduzenja(u.ID); err == nil {
		t.Error("povijest bez odluka o opozivu prošla je bez greške")
	}
	// na profilu dužnost ostaje i kad se dan opoziva ne da pročitati
	if prijasnje, err := m.racuni(k).GetPastDutiesForUser(u.ID); err != nil || len(prijasnje) != 1 || prijasnje[0].OpozvanoAt != nil {
		t.Errorf("prijašnje dužnosti bez dana opoziva: %+v, %v", prijasnje, err)
	}
}
