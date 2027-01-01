package repository

import (
	"encoding/json"
	"fmt"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"gocop/internal/ledger"
	"gocop/internal/models"
	"gocop/internal/razmjena"
)

// obnovi i primijeniSve rade isto što i pokretanje programa i ponovno
// primanje cijele knjige
func obnovi(t *testing.T, c *cvor) {
	t.Helper()
	_, err := ReplaySurface(ctxRaz, c.db, c.rec)
	nuzno(t, err)
	_, err = ObnoviPovrsinu(ctxRaz, c.db, c.rec)
	nuzno(t, err)
}

func primijeniSve(t *testing.T, c *cvor) {
	t.Helper()
	vs, err := c.rec.Since(ctxRaz, "", 0)
	nuzno(t, err)
	nuzno(t, ApplyVersions(ctxRaz, c.db, c.rec, vs))
}

func popravi(t *testing.T, c *cvor) {
	t.Helper()
	_, err := PopraviNecitljivaVremena(ctxRaz, c.db, c.rec)
	nuzno(t, err)
}

// kakoPriPokretanju zove provjeru nakon popravka, nakon obnove i nakon
// ponovne primjene, istim redom kao cmd/gocop
func kakoPriPokretanju(t *testing.T, c *cvor, provjera func(kad string)) {
	t.Helper()
	popravi(t, c)
	provjera("nakon popravka")
	obnovi(t, c)
	provjera("nakon obnove")
	primijeniSve(t, c)
	provjera("nakon ponovne primjene")
	obnovi(t, c)
	provjera("nakon druge obnove")
}

// kvariKnjigu upisuje nečitljivo vrijeme u verzije računa i dužnosti: u
// sadržaj ili kao vrijeme nastanka, u sve ili samo u zadnju verziju zapisa
func kvariKnjigu(t *testing.T, c *cvor, uSadrzaju bool, samoZadnja string) {
	t.Helper()
	upit, los := `UPDATE record_versions SET created_at = ?`, any(godina10000)
	if uSadrzaju {
		upit, los = `UPDATE record_versions SET payload = json_set(payload, '$.created_at', ?)`, "0000-06-01T00:00:00Z"
	}
	upit += ` WHERE entity IN ('users', 'duties')`
	args := []any{los}
	if samoZadnja != "" {
		upit += ` AND version_id = (SELECT MAX(version_id) FROM record_versions WHERE entity_id = ?)`
		args = append(args, samoZadnja)
	}
	r, err := c.db.Exec(upit, args...)
	nuzno(t, err)
	if n, err := r.RowsAffected(); err != nil || n == 0 {
		t.Fatal("nijedna verzija nije promijenjena")
	}
}

// stanjeRacuna su polja računa o kojima ovisi prijava i ovlast
func stanjeRacuna(t *testing.T, c *cvor, id uuid.UUID) string {
	t.Helper()
	if !imaRedak(t, c, "users", id.String()) {
		return "nema"
	}
	return "aktivan=" + stupacRacuna(t, c, id, "is_active") + " admin=" + stupacRacuna(t, c, id, "is_global_admin") +
		" lozinka=" + stupacRacuna(t, c, id, "password_hash")
}

func vrijediDuznost(t *testing.T, c *cvor, korisnik uuid.UUID) bool {
	t.Helper()
	d, err := NewUserRepository(c.db, c.rec).GetDutiesForUser(korisnik)
	nuzno(t, err)
	return len(d) > 0
}

// Isti račun i ista dužnost s istim verzijama izgledaju jednako, kojim god
// redom ispravna verzija i ona s nečitljivim vremenom stigle, i nakon obnove.
// Vrijeme je iz oznake verzije, a dužnost s nečitljivim istekom je istekla.
func TestNecitljivoVrijemePrava(t *testing.T) {
	zaSlucajeveRazmjene(t)
	provjereno := 0
	for _, s := range slucajeviRazmjene() {
		if !nosiPrava(s.entitet) {
			continue
		}
		provjereno++
		t.Run(s.entitet, func(t *testing.T) {
			a := noviCvor(t, "ured")
			s.napravi(t, a)
			id := jedinoIzKnjige(t, a, s.entitet)
			ispravne, err := a.rec.Since(ctxRaz, "", 0)
			nuzno(t, err)
			top, err := a.rec.Latest(ctxRaz, s.entitet, id)
			nuzno(t, err)
			izvedena := func(p json.RawMessage) ledger.Version {
				v := *top
				v.VersionID, v.NodeID, v.Payload = noviVid(t), "laptop", p
				return v
			}
			los, _ := sNemogucimVremenima(t, top.Payload)
			kriva := izvedena(los)
			uzor := noviCvor(t, "server")
			primi(t, uzor, ispravne)
			ispravno := redak(t, uzor, s, id)

			var prvi map[string]any
			for ime, paketi := range map[string][][]ledger.Version{
				"ispravna pa neispravna": {ispravne, {kriva}},
				"neispravna pa ispravna": {{kriva}, ispravne},
				"zajedno":                {append([]ledger.Version{kriva}, ispravne...)},
			} {
				b := noviCvor(t, "server")
				for _, p := range paketi {
					primi(t, b, p)
				}
				primljeno := redak(t, b, s, id)
				obnovi(t, b)
				if ima := redak(t, b, s, id); ima == nil || !reflect.DeepEqual(ima, primljeno) {
					t.Errorf("%s: nakon obnove %v\nprije %v", ime, ima, primljeno)
				}
				bezIzracunatogIsteka(t, primljeno)
				// created_at ostaje onaj s kojim je zapis nastao
				delete(primljeno, "created_at")
				if prvi == nil {
					prvi = primljeno
				}
				if !reflect.DeepEqual(primljeno, prvi) {
					t.Errorf("%s: %v\ninače %v", ime, primljeno, prvi)
				}
				provjeriVremena(t, s.entitet, primljeno, ispravno, kriva.VersionID)

				spomenik := izvedena(top.Payload)
				spomenik.Archived = true
				spomenik = sNemogucimNastankom(t, spomenik)
				izravnoUKnjigu(t, b.db, spomenik)
				nuzno(t, ApplyVersions(ctxRaz, b.db, b.rec, []ledger.Version{spomenik}))
				obnovi(t, b)
				ima := redak(t, b, s, id)
				delete(ima, "created_at")
				bezIzracunatogIsteka(t, ima)
				if !reflect.DeepEqual(ima, prvi) {
					t.Errorf("%s: brisanje je vrijedilo i prije popravka: %v", ime, ima)
				}
				popravi(t, b)
				obnovi(t, b)
				if ima := redak(t, b, s, id); ima != nil {
					t.Errorf("%s: nakon popravka vremena nastanka brisanje ne vrijedi: %v", ime, ima)
				}

				izmjena := izvedena(top.Payload)
				if s.entitet == EntityUsers { // inače je to prijava sa starim podacima
					izmjena = sPoljem(t, izmjena, "updated_at", time.Now().UTC())
				}
				primi(t, b, []ledger.Version{izmjena})
				nova := redak(t, b, s, id)
				treba := redak(t, uzor, s, id)
				for _, stupac := range []string{"created_at", "updated_at"} {
					delete(nova, stupac)
					delete(treba, stupac)
				}
				if !reflect.DeepEqual(nova, treba) {
					t.Errorf("%s: nova ispravna verzija daje %v\ntreba %v", ime, nova, treba)
				}
				brisanje := izvedena(los)
				brisanje.Archived = true
				primi(t, b, []ledger.Version{brisanje})
				if ima := redak(t, b, s, id); ima != nil {
					t.Errorf("%s: obrisan zapis je ostao: %v", ime, ima)
				}
			}
		})
	}
	if provjereno != 2 {
		t.Errorf("provjereno %d entiteta", provjereno)
	}
}

func provjeriVremena(t *testing.T, entitet string, ima, ispravno map[string]any, versionID string) {
	t.Helper()
	oznaka, istek := vrijemeIzOznake(versionID), istekPoOznaci(versionID)
	for polje, x := range ima {
		kad := oznaka
		if polje == "expires_at" || polje == "rok" {
			kad = istek
		}
		tekst, _ := x.(string)
		v, err := time.Parse(time.RFC3339Nano, tekst)
		if err == nil && !v.Equal(kad) {
			t.Errorf("%s.%s: %v, a treba %v", entitet, polje, v, kad)
		}
		if err != nil && !reflect.DeepEqual(x, ispravno[polje]) {
			t.Errorf("%s.%s: %v, a treba %v", entitet, polje, x, ispravno[polje])
		}
	}
}

// Isključen račun, nova lozinka i oduzeta zastavica ostaju takvi i kad se
// zadnjoj verziji ne da pročitati samo vrijeme, na računalu izvan mreže i na
// onom s ključem mreže, s popravkom i bez njega.
func TestPravaRacunaOstajuNakonPopravka(t *testing.T) {
	for _, mreza := range []bool{false, true} {
		for _, uSadrzaju := range []bool{false, true} {
			for sto, promijeni := range map[string]func(u *models.User){
				"isključen račun":          func(u *models.User) { u.IsActive = false },
				"nova lozinka":             func(u *models.User) { u.PasswordHash = "nova" },
				"oduzeta zastavica":        func(u *models.User) { u.IsGlobalAdmin = false },
				"administrator, isključen": func(u *models.User) { u.IsActive = false },
			} {
				t.Run(fmt.Sprintf("mreža %v, u sadržaju %v, %s", mreza, uSadrzaju, sto), func(t *testing.T) {
					var c *cvor
					var r *UserRepository
					if mreza {
						m := novaMreza(t)
						c, r = m.kljucem, m.racuni(m.kljucem)
					} else {
						sNedovrsenima(t)
						c = noviCvor(t, "ured")
						r = NewUserRepository(c.db, c.rec)
					}
					uzDrugogAdministratora(t, c)
					u := noviRacun("iva")
					u.IsGlobalAdmin = strings.Contains(sto, "zastavica") || strings.Contains(sto, "administrator")
					nuzno(t, r.CreateUser(&u, nil))
					promijeni(&u)
					nuzno(t, r.UpdateUser(&u))
					kvariKnjigu(t, c, uSadrzaju, u.ID.String())
					pokvariVremena(t, c, praviloZa(t, EntityUsers), u.ID.String(), godina10000, "updated_at")
					treba := stanjeRacuna(t, c, u.ID)
					kakoPriPokretanju(t, c, func(kad string) {
						if ima := stanjeRacuna(t, c, u.ID); ima != treba {
							t.Errorf("%s: %s, a treba %s", kad, ima, treba)
						}
					})
				})
			}
		}
	}
}

// losaDuznost je dužnost računa na oba računala mreže i njezina druga
// verzija s nečitljivim istekom
func losaDuznost(t *testing.T, m mrezaRacunala, uloga models.Role, opozvana bool, los string) (models.User, models.Duty, ledger.Version) {
	t.Helper()
	k := m.kljucem
	u := noviRacun("iva")
	nuzno(t, m.racuni(k).CreateUser(&u, nil))
	rok, sektor := time.Now().AddDate(1, 0, 0).UTC().Truncate(time.Second), "B"
	d := models.Duty{ID: uuid.New(), UserID: u.ID, Title: "Zamjena", Role: uloga, ScopeType: models.ScopeAll, IsTemporary: true, ExpiresAt: &rok, Rok: &rok}
	if uloga == models.RoleSectorLeader {
		d.ScopeType, d.SectorID = models.ScopeSector, &sektor
	}
	nuzno(t, m.racuni(k).AddDuty(&d))
	for _, c := range m.ostala {
		posalji(t, k, c)
	}
	d2 := d
	d2.IsActive = !opozvana
	v := verzijaZa(t, EntityDuties, d.ID.String(), noviVid(t), d2)
	var polja map[string]any
	nuzno(t, json.Unmarshal(v.Payload, &polja))
	polja["expires_at"] = los
	b, err := json.Marshal(polja)
	nuzno(t, err)
	v.Payload, v.CreatedAt = b, time.Now()
	return u, d2, v
}

// Dužnost koju popravak zatekne s nečitljivim istekom odmah je istekla i
// takva ostaje nakon obnove i ponovne primjene, i opozvana i ona koja nije.
func TestDuznostSNecitljivimIstekomOstajeIstekla(t *testing.T) {
	for _, uloga := range []models.Role{models.RoleNationalDeputy, models.RoleSectorLeader} {
		for _, opozvana := range []bool{false, true} {
			for los, naPovrsini := range map[string]time.Time{"0000-06-01T00:00:00Z": godina0, nemoguceVrijeme: godina10000} {
				t.Run(fmt.Sprintf("%s, opozvana %v, %s", uloga, opozvana, los), func(t *testing.T) {
					m := novaMreza(t, laptopMreze)
					b := m.ostala[0]
					u, d, v := losaDuznost(t, m, uloga, opozvana, los)
					izravnoUKnjigu(t, b.db, v)
					_, err := b.db.Exec(`UPDATE duties SET expires_at = ?, is_active = ? WHERE id = ?`, naPovrsini, boolInt(d.IsActive), d.ID.String())
					nuzno(t, err)
					kakoPriPokretanju(t, b, func(kad string) {
						if vrijediDuznost(t, b, u.ID) {
							t.Errorf("%s: dužnost vrijedi", kad)
						}
						var aktivna bool
						var istek time.Time
						nuzno(t, b.db.QueryRow(`SELECT is_active, expires_at FROM duties WHERE id = ?`, d.ID.String()).Scan(&aktivna, &istek))
						if aktivna == opozvana || !istek.Equal(istekPoOznaci(v.VersionID)) {
							t.Errorf("%s: aktivna %v, istek %v", kad, aktivna, istek)
						}
					})
				})
			}
		}
	}
}

// Raniji program potpisao je potvrdu dužnosti s istekom ili rokom izvan
// godina od 1. do 9999. kakav je pročitao. Dužnost je po njoj istekla na
// svakom računalu, i onom koje je dotad nije imalo, dok joj administrator ne
// upiše novi rok.
func TestPotvrdaRanijegProgramaSNemogucimIstekom(t *testing.T) {
	for los, sekundi := range map[string]int64{"0000-06-01T00:00:00Z": godina0.Unix(), nemoguceVrijeme: 253402317000} {
		for _, polje := range []string{"istek", "rok"} {
			t.Run(polje+" "+los, func(t *testing.T) {
				m := novaMreza(t, laptopMreze, treceRacunalo)
				k, b, novo := m.kljucem, m.ostala[0], noviCvor(t, "novo")
				u, d, v := losaDuznost(t, m, models.RoleNationalDeputy, false, los)
				p := pravaDuznostiZapis{Racun: u.ID.String(), Uloga: string(d.Role), Aktivna: true, Privremena: true, Istek: sekunde(d.ExpiresAt), Rok: &sekundi}
				if polje == "istek" {
					p.Istek, p.Rok = &sekundi, sekunde(d.Rok)
				}
				izravnoUKnjigu(t, k.db, v)
				tx, err := k.db.Begin()
				nuzno(t, err)
				defer tx.Rollback()
				nuzno(t, potpisiSPravima(ctxRaz, tx, k.rec, m.potpis, v, uJSON(p), razmjena.OdlukaPotvrdeno, razmjena.NacinOdluka, "ana"))
				nuzno(t, tx.Commit())
				obnovi(t, k)
				uMrezu(t, novo, m.potpis.kljuc.Public)
				svi := []*cvor{k, b, m.ostala[1], novo}
				for _, c := range svi {
					if c != k {
						posalji(t, k, c)
					}
					kakoPriPokretanju(t, c, func(kad string) {
						if vrijediDuznost(t, c, u.ID) || len(cekaju(t, c)) != 0 {
							t.Errorf("%s, %s: dužnost vrijedi ili čeka", c.ime, kad)
						}
						ima, err := NewUserRepository(c.db, c.rec).GetDuty(d.ID)
						if err != nil || ima.ExpiresAt == nil || !ima.ExpiresAt.Equal(istekPoOznaci(v.VersionID)) || ima.Rok == nil || !ima.Rok.Equal(*ima.ExpiresAt) {
							t.Errorf("%s, %s: dužnost %+v (%v)", c.ime, kad, ima, err)
						}
					})
				}
				if n, err := PotpisiStanjePrava(ctxRaz, k.db, k.rec, m.potpis); n != 0 || err != nil {
					t.Errorf("ponovno potpisano %d (%v)", n, err)
				}

				novi := time.Now().AddDate(0, 1, 0).UTC().Truncate(time.Second)
				d.ExpiresAt, d.Rok = &novi, &novi
				nuzno(t, m.racuni(k).UpdateDuty(&d))
				for _, c := range svi {
					if c != k {
						posalji(t, k, c)
					}
					if !vrijediDuznost(t, c, u.ID) {
						t.Errorf("%s: dužnost s novim rokom ne vrijedi", c.ime)
					}
				}
			})
		}
	}
}

// Dužnost s nečitljivim istekom koja tek stigne razmjenom ide kao svaka
// promjena prava: dužnost uprave čeka potvrdu, a dotad vrijede sadašnja prava.
func TestNecitljivIstekIzRazmjene(t *testing.T) {
	for uloga, vrijedi := range map[models.Role]bool{models.RoleNationalDeputy: true, models.RoleSectorLeader: false} {
		m := novaMreza(t, laptopMreze)
		k, b := m.kljucem, m.ostala[0]
		u, d, v := losaDuznost(t, m, uloga, false, nemoguceVrijeme)
		for _, c := range []*cvor{k, b} {
			izravnoUKnjigu(t, c.db, v)
			primijeniSve(t, c)
			obnovi(t, c)
			if vrijediDuznost(t, c, u.ID) != vrijedi || (len(cekaju(t, c)) == 1) != vrijedi {
				t.Errorf("%s na %s: vrijedi %v, čeka %d", uloga, c.ime, !vrijedi, len(cekaju(t, c)))
			}
		}
		if !vrijedi {
			continue
		}
		nuzno(t, PotvrdiPromjenuPrava(ctxRaz, k.db, k.rec, m.potpis, v.VersionID, "ana"))
		posalji(t, k, b)
		for _, c := range []*cvor{k, b} {
			obnovi(t, c)
			if vrijediDuznost(t, c, u.ID) || len(cekaju(t, c)) != 0 {
				t.Errorf("%s: potvrđen prestanak dužnosti %s nije na snazi", c.ime, d.ID)
			}
		}
	}
}

// Trag popravka prestaje s novijom verzijom koja je na snazi i s potpisanom
// odlukom o verziji s nečitljivim istekom. Novija verzija koja tek čeka
// potvrdu ne vraća raniju dužnost.
func TestTragIstekaPrestaje(t *testing.T) {
	for _, s := range []struct {
		opis             string
		uloga            models.Role
		odluka           string // o verziji s nečitljivim istekom
		nova             bool
		vrijedi, potvrda bool
	}{
		{"nova verzija bez uprave", models.RoleSectorLeader, "", true, true, false},
		{"nova verzija uprave čeka, pa je potvrđena", models.RoleNationalDeputy, "", true, false, true},
		{"odbijen nečitljiv istek", models.RoleNationalDeputy, PravaOdbijeno, false, true, false},
		{"potvrđen nečitljiv istek", models.RoleNationalDeputy, PravaPotvrdeno, false, false, false},
	} {
		t.Run(s.opis, func(t *testing.T) {
			m := novaMreza(t, laptopMreze)
			k, b := m.kljucem, m.ostala[0]
			u, d, v := losaDuznost(t, m, s.uloga, false, nemoguceVrijeme)
			izravnoUKnjigu(t, k.db, v)
			izravnoUKnjigu(t, b.db, v)
			primijeniSve(t, k)
			_, err := b.db.Exec(`UPDATE duties SET expires_at = ? WHERE id = ?`, godina10000, d.ID.String())
			nuzno(t, err)
			popravi(t, b)
			obnovi(t, b)
			if vrijediDuznost(t, b, u.ID) {
				t.Fatal("dužnost vrijedi odmah nakon popravka")
			}
			if s.odluka != "" {
				nuzno(t, odluciOPravima(ctxRaz, k.db, k.rec, m.potpis, v.VersionID, "ana", s.odluka))
			}
			nova := verzijaZa(t, EntityDuties, d.ID.String(), noviVid(t), func() models.Duty {
				rok := time.Now().AddDate(2, 0, 0).UTC().Truncate(time.Second)
				d.ExpiresAt, d.Rok = &rok, &rok
				return d
			}())
			if s.nova {
				primi(t, k, []ledger.Version{nova})
			}
			posalji(t, k, b)
			obnovi(t, b)
			if vrijediDuznost(t, b, u.ID) != s.vrijedi {
				t.Errorf("dužnost vrijedi %v", !s.vrijedi)
			}
			if s.potvrda {
				nuzno(t, PotvrdiPromjenuPrava(ctxRaz, k.db, k.rec, m.potpis, nova.VersionID, "ana"))
				posalji(t, k, b)
				obnovi(t, b)
				if !vrijediDuznost(t, b, u.ID) {
					t.Error("potvrđena nova dužnost ne vrijedi")
				}
			}
		})
	}
}

// Gumb „Obriši neispravne zapise” ne miče račun ni ne vraća dužnost koju je
// popravak istekao
func TestBrisanjeNeispravnihOstavljaPrava(t *testing.T) {
	m := novaMreza(t, laptopMreze)
	k, b := m.kljucem, m.ostala[0]
	admin := noviAdmin("ana")
	nuzno(t, m.racuni(k).CreateUser(&admin, nil))
	u, d, v := losaDuznost(t, m, models.RoleSectorLeader, false, "0000-06-01T00:00:00Z")
	izravnoUKnjigu(t, b.db, v)
	_, err := b.db.Exec(`UPDATE duties SET expires_at = ? WHERE id = ?`, godina0, d.ID.String())
	nuzno(t, err)
	letva := verzijaZa(t, EntityStations, "s-neispravna", noviVid(t), map[string]string{"id": "s-neispravna"})
	izravnoUKnjigu(t, b.db, sNemogucimNastankom(t, letva))
	_, err = b.db.Exec(`UPDATE record_versions SET created_at = ? WHERE entity_id IN (?, ?)
		AND version_id IN (SELECT MAX(version_id) FROM record_versions GROUP BY entity_id)`, godina10000, admin.ID.String(), d.ID.String())
	nuzno(t, err)
	popravi(t, b)
	obnovi(t, b)
	treba := stanjeRacuna(t, b, admin.ID)
	obrisane, err := b.rec.ObrisiNeispravne(ctxRaz, time.Now(), true)
	nuzno(t, err)
	if len(obrisane) != 1 {
		t.Fatalf("obrisano %d, a neispravna je samo verzija letve", len(obrisane))
	}
	obnovi(t, b)
	if ima := stanjeRacuna(t, b, admin.ID); ima != treba || !strings.Contains(ima, "admin=1") {
		t.Errorf("račun: %s, a bio je %s", ima, treba)
	}
	if vrijediDuznost(t, b, u.ID) {
		t.Error("dužnost opet vrijedi")
	}
}

// Račun kojem knjiga ima samo verzije s nečitljivim vremenom dolazi i na
// računalo koje ga još nema, s istim stanjem
func TestNovoRacunaloDobivaRacunSNecitljivimVremenom(t *testing.T) {
	for _, uSadrzaju := range []bool{true, false} {
		m := novaMreza(t, laptopMreze, treceRacunalo)
		k, c := m.kljucem, m.ostala[1]
		u := noviRacun("iva")
		nuzno(t, m.racuni(k).CreateUser(&u, nil))
		kvariKnjigu(t, k, uSadrzaju, "")
		popravi(t, k)
		posalji(t, k, c)
		obnovi(t, c)
		if ima, treba := stanjeRacuna(t, c, u.ID), stanjeRacuna(t, k, u.ID); ima != treba || ima == "nema" {
			t.Errorf("u sadržaju %v: %s, a treba %s", uSadrzaju, ima, treba)
		}
	}
}

// Promjena prava s nečitljivim vremenom čeka potvrdu kao svaka druga
func TestTudjaPromjenaSNecitljivimVremenomCeka(t *testing.T) {
	m := novaMreza(t, laptopMreze)
	k, b := m.kljucem, m.ostala[0]
	u := noviAdmin("ana")
	nuzno(t, m.racuni(k).CreateUser(&u, nil))
	posalji(t, k, b)
	treba := stanjeRacuna(t, b, u.ID)
	x := u
	x.PasswordHash = "druga"
	v := tudjiRacun(t, x)
	v.Payload = zamijeniPolje(t, v.Payload, "updated_at", nemoguceVrijeme)
	for _, c := range []*cvor{k, b} {
		nuzno(t, primiPaket(t, c, v))
		obnovi(t, c)
		if ima := stanjeRacuna(t, c, u.ID); ima != treba || len(cekaju(t, c)) != 1 {
			t.Errorf("%s: %s, čeka %d", c.ime, ima, len(cekaju(t, c)))
		}
	}
	nuzno(t, PotvrdiPromjenuPrava(ctxRaz, k.db, k.rec, m.potpis, v.VersionID, "ana"))
	posalji(t, k, b)
	for _, c := range []*cvor{k, b} {
		obnovi(t, c)
		if ima := stanjeRacuna(t, c, u.ID); !strings.Contains(ima, "lozinka=druga") || len(cekaju(t, c)) != 0 {
			t.Errorf("%s nakon potvrde: %s, čeka %d", c.ime, ima, len(cekaju(t, c)))
		}
	}
}

func zamijeniPolje(t *testing.T, sadrzaj []byte, polje string, vrijednost any) []byte {
	t.Helper()
	var m map[string]any
	nuzno(t, json.Unmarshal(sadrzaj, &m))
	m[polje] = vrijednost
	b, err := json.Marshal(m)
	nuzno(t, err)
	return b
}

// Račun kojem računalo s ključem ima samo verzije s nečitljivim vremenom
// dobiva potvrdu stanja, pa ga prijava na drugom računalu ne miče, ni kad
// drugo računalo prije prijelaza račun još nije imalo.
func TestPotvrdaStanjaUzNecitljivoVrijeme(t *testing.T) {
	for _, prijelaz := range []bool{true, false} {
		for _, uSadrzaju := range []bool{true, false} {
			for _, imaGa := range []bool{true, false} {
				t.Run(fmt.Sprintf("prijelaz gotov %v, u sadržaju %v, drugo računalo ima račun %v", prijelaz, uSadrzaju, imaGa), func(t *testing.T) {
					m := novaMrezaBezPrijelaza(t, laptopMreze)
					if prijelaz {
						m = novaMreza(t, laptopMreze)
					}
					k, b := m.kljucem, m.ostala[0]
					u := noviAdmin("ana")
					nuzno(t, NewUserRepository(k.db, k.rec).CreateUser(&u, nil)) // kao stariji program, bez potvrde
					vs, err := k.rec.Since(ctxRaz, "", 0)
					nuzno(t, err)
					_, err = b.rec.Apply(ctxRaz, vs)
					nuzno(t, err)
					racunala := []*cvor{k}
					if imaGa {
						_, err = b.db.Exec(`INSERT INTO users (id, username, password_hash, full_name, org_type, is_global_admin, is_active, created_at, updated_at)
							VALUES (?, 'ana', 'h', 'Ana', 'HRVATSKE_VODE', 1, 1, ?, ?)`, u.ID.String(), vrijemePunila, vrijemePunila)
						nuzno(t, err)
						racunala = append(racunala, b)
					}
					kvariKnjigu(t, k, uSadrzaju, "")
					kvariKnjigu(t, b, uSadrzaju, "")
					popravi(t, b) // svako računalo pri pokretanju
					for _, c := range racunala {
						pokvariVremena(t, c, praviloZa(t, EntityUsers), u.ID.String(), godina10000, "created_at", "updated_at")
						popravi(t, c)
						obnovi(t, c)
					}
					treba := stanjeRacuna(t, k, u.ID)
					_, err = PotpisiStanjePrava(ctxRaz, k.db, k.rec, m.potpis)
					nuzno(t, err)
					if n := len(potvrdeUKnjizi(t, k, u.ID.String())); n != 1 {
						t.Errorf("potvrda stanja: %d", n)
					}
					posalji(t, k, b)
					obnovi(t, b)
					if !imaRedak(t, b, "users", u.ID.String()) {
						t.Fatal("drugo računalo nema račun")
					}
					nuzno(t, m.racuni(b).MarkLogin(u.ID, time.Now()))
					posalji(t, b, k)
					for _, c := range []*cvor{k, b} {
						obnovi(t, c)
						if ima := stanjeRacuna(t, c, u.ID); !strings.HasPrefix(ima, "aktivan=1 admin=1") || !strings.HasPrefix(treba, "aktivan=1 admin=1") {
							t.Errorf("%s nakon prijave: %s, a bilo je %s", c.ime, ima, treba)
						}
					}
				})
			}
		}
	}
}

// Potpisano oduzimanje prava vrijedi i kad su verzije računa na drugom
// računalu s nečitljivim vremenom
func TestPotpisanoOduzimanjeUzNecitljivoVrijeme(t *testing.T) {
	m := novaMreza(t, laptopMreze)
	k, b := m.kljucem, m.ostala[0]
	u := noviAdmin("ana")
	nuzno(t, m.racuni(k).CreateUser(&u, nil))
	posalji(t, k, b)
	for _, c := range []*cvor{k, b} {
		kvariKnjigu(t, c, true, "")
		pokvariVremena(t, c, praviloZa(t, EntityUsers), u.ID.String(), godina0, "created_at")
		popravi(t, c)
		obnovi(t, c)
	}
	uzDrugogAdministratora(t, k)
	u.IsGlobalAdmin, u.IsActive = false, false
	nuzno(t, m.racuni(k).UpdateUser(&u))
	kvariKnjigu(t, k, true, "") // i nova verzija nosi isto vrijeme
	posalji(t, k, b)
	obnovi(t, b)
	if ima := stanjeRacuna(t, b, u.ID); !strings.HasPrefix(ima, "aktivan=0 admin=0") {
		t.Errorf("na drugom računalu %s", ima)
	}
}

// Popravak vremena nastanka ne mijenja što na računalu vrijedi, bila verzija
// potpisana ili ne, a drugo pokretanje u knjizi ne mijenja više ništa
func TestPopravakNastankaNeMijenjaStanje(t *testing.T) {
	for _, nastala := range []any{godina0, godina10000} {
		for _, potpis := range []string{"", "UA=="} {
			c := noviCvor(t, "ured")
			r, u := NewUserRepository(c.db, c.rec), noviRacun("iva")
			nuzno(t, r.CreateUser(&u, nil))
			d := models.Duty{UserID: u.ID, Title: "Voditelj", Role: models.RoleNationalDeputy, ScopeType: models.ScopeAll, IsActive: true}
			nuzno(t, r.AddDuty(&d))
			u.Phone = "12"
			nuzno(t, r.UpdateUser(&u))
			tekst := func(upit string, args ...any) (v string) {
				t.Helper()
				nuzno(t, c.db.QueryRow(upit, args...).Scan(&v))
				return v
			}
			stanje := func() string {
				return stanjeRacuna(t, c, u.ID) + tekst(`SELECT phone || is_active FROM users WHERE id = ?`, u.ID.String()) +
					tekst(`SELECT role || scope_type || is_active FROM duties WHERE id = ?`, d.ID.String())
			}
			knjiga := func() string {
				return tekst(`SELECT group_concat(version_id || archived || payload || created_at || potpis || kljuc_autora || COALESCE(primljeno, ''), char(10)) FROM record_versions`)
			}
			bilo := stanje()
			_, err := c.db.Exec(`UPDATE record_versions SET created_at = ?1, primljeno = ?1, potpis = ?2, kljuc_autora = ?2 WHERE entity IN ('users', 'duties')`, nastala, potpis)
			nuzno(t, err)
			kakoPriPokretanju(t, c, func(kad string) {
				if ima := stanje(); ima != bilo {
					t.Errorf("%v, potpis %q, %s: %s, a bilo je %s", nastala, potpis, kad, ima, bilo)
				}
			})
			poslije := knjiga()
			if p, err := PopraviNecitljivaVremena(ctxRaz, c.db, c.rec); err != nil || p.String() != "" || knjiga() != poslije {
				t.Errorf("%v, potpis %q: drugo pokretanje %q (%v)", nastala, potpis, p.String(), err)
			}
		}
	}
}

// Brisanje računa s nemogućim vremenom nastanka vrijedi nakon popravka, na
// računalu koje ga je imalo i na onom koje ga dobije od njega. U dnevniku
// ostane koliko je verzija popravljeno i kojoj je skinut potpis.
func TestBrisanjeSNemogucimNastankomVrijedi(t *testing.T) {
	a, b := noviCvor(t, "ured"), noviCvor(t, "laptop")
	u := noviRacun("iva")
	r := NewUserRepository(a.db, a.rec)
	nuzno(t, r.CreateUser(&u, nil))
	posalji(t, a, b)
	spomenik := sNemogucimNastankom(t, spomenikOd(verzijaZa(t, EntityUsers, u.ID.String(), noviVid(t), map[string]string{"id": u.ID.String()})))
	izravnoUKnjigu(t, a.db, spomenik)
	_, err := a.db.Exec(`UPDATE record_versions SET potpis = 'UA==', kljuc_autora = 'Sw==' WHERE version_id = ?`, spomenik.VersionID)
	nuzno(t, err)
	p, err := PopraviNecitljivaVremena(ctxRaz, a.db, a.rec)
	nuzno(t, err)
	if opis := p.String(); !strings.Contains(opis, "u knjizi 1") || !strings.Contains(opis, spomenik.VersionID) {
		t.Errorf("dnevnik: %q", opis)
	}
	obnovi(t, a)
	if obrisan, err := r.RacunObrisan(u.ID); err != nil || !obrisan {
		t.Errorf("račun obrisan %v (%v)", obrisan, err)
	}
	posalji(t, a, b)
	obnovi(t, b)
	if ima := stanjeRacuna(t, b, u.ID); ima != "nema" {
		t.Errorf("na drugom računalu %s", ima)
	}
}

// Račun administratora koji je računalo s ključem mreže odbilo ne ostaje ni
// na računalu na kojem je otvoren, i kad mu se vrijeme u knjizi ne da
// pročitati
func TestOdbijenAdministratorSNecitljivimVremenom(t *testing.T) {
	for _, los := range []string{"0000-06-01T00:00:00Z", nemoguceVrijeme} {
		m := novaMreza(t, laptopMreze, treceRacunalo)
		k, b, c := m.kljucem, m.ostala[0], m.ostala[1]
		u := noviAdmin("ana")
		nuzno(t, m.racuni(b).CreateUser(&u, nil))
		_, err := b.db.Exec(`UPDATE record_versions SET payload = json_set(payload, '$.updated_at', ?) WHERE entity_id = ?`, los, u.ID.String())
		nuzno(t, err)
		posaljiKanalom(t, b, k, "")
		ceka := cekajuVerzije(t, k)
		if len(ceka) != 1 {
			t.Fatalf("%s: čeka %v", los, ceka)
		}
		nuzno(t, OdbijPromjenuPrava(ctxRaz, k.db, k.rec, m.potpis, ceka[0], "iva"))
		for _, r := range []*cvor{b, c} {
			posaljiKanalom(t, k, r, "")
		}
		for _, r := range []*cvor{k, b, c} {
			kakoPriPokretanju(t, r, func(kad string) {
				if ima := stanjeRacuna(t, r, u.ID); ima != "nema" {
					t.Errorf("%s, %s, %s: %s", los, r.ime, kad, ima)
				}
			})
		}
	}
}
