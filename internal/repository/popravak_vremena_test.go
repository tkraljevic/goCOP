package repository

import (
	"database/sql"
	"encoding/json"
	"errors"
	"maps"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"gocop/internal/ledger"
	"gocop/internal/models"
	"gocop/internal/razmjena"
)

// Vremena koja je stariji program mogao upisati, a iz baze se ne daju
// pročitati ili nisu ispravna
var (
	godina10000 = time.Date(10000, 1, 1, 4, 30, 0, 0, time.UTC)
	godina0     = time.Date(0, 6, 1, 0, 0, 0, 0, time.UTC)
)

// bezPopravkaVremena su tablice s vremenom koje popravak ne dira, sa zašto
var bezPopravkaVremena = map[string]string{
	"peers":       "zapis računala čita sloj razmjene, i s nečitljivim vremenom",
	"memberships": "potpisano; vrijeme se ne smije mijenjati",
	"ovlasti":     "potpisano; vrijeme se ne smije mijenjati",
	"opozivi":     "potpisano; vrijeme se ne smije mijenjati",

	"record_versions": "knjiga verzija se ne prepisuje",

	"dan_posla": lokalnoVrijeme, "data_fixups": lokalnoVrijeme, "hidroview_racuni": lokalnoVrijeme, "kodovi_prijave": lokalnoVrijeme,
	"network": lokalnoVrijeme, "obnova_obradjena": lokalnoVrijeme, "peer_sync": lokalnoVrijeme, "pocetne_lozinke_cekaju": lokalnoVrijeme,
	"pomocnik_kljucevi": lokalnoVrijeme, "pomocnik_pozivi": lokalnoVrijeme, "popravljena_vremena": lokalnoVrijeme, "posta_racuni": lokalnoVrijeme,
	"potpisi_slike": lokalnoVrijeme, "prava_na_potvrdi": lokalnoVrijeme, "preuzimanja_letve": lokalnoVrijeme, "prijave_gresaka_posta": lokalnoVrijeme,
	"prijave_na_cekanju": lokalnoVrijeme, "racuni_sustava": lokalnoVrijeme, "razmjena_odbijeno": lokalnoVrijeme, "reading_follows": lokalnoVrijeme,
	"rupe_knjige": lokalnoVrijeme, "rupe_pravilo": lokalnoVrijeme, "sessions": lokalnoVrijeme, "sync_log": lokalnoVrijeme,
	"opozvane_duznosti": lokalnoVrijeme, "vracene_izmjene_racuna": lokalnoVrijeme, "zaboravljena_javna": lokalnoVrijeme, "zapamcena_racunala": lokalnoVrijeme,
}

const lokalnoVrijeme = "lokalna tablica: vrijeme upisuje samo ovo računalo, razmjenom ne stiže"

// Svaki stupac s vremenom ima pravilo popravka, ili je njegova tablica među
// iznimkama. Kad ovo padne za novu tablicu, dodaj je u tabliceVremena.
func TestTabliceVremenaPotpune(t *testing.T) {
	c := noviCvor(t, "ured")
	uBazi := map[string][]string{}
	nuzno(t, citajRedove(ctxRaz, c.db, `SELECT m.name, p.name FROM sqlite_master m, pragma_table_info(m.name) p
		WHERE m.type = 'table' AND (p.type LIKE 'DATE%' OR p.type LIKE 'TIME%')`, nil, func(rows *sql.Rows) error {
		var tablica, stupac string
		err := rows.Scan(&tablica, &stupac)
		uBazi[tablica] = append(uBazi[tablica], stupac)
		return err
	}))
	imaPravilo := map[string]bool{}
	for _, p := range tabliceVremena {
		imaPravilo[p.tablica] = true
		pravila, stupci := slices.Sorted(slices.Values(p.sviStupci())), slices.Sorted(slices.Values(uBazi[p.tablica]))
		if !slices.Equal(pravila, stupci) {
			t.Errorf("%s: pravilo ima stupce %v, a tablica %v", p.tablica, pravila, stupci)
		}
		if (p.trenutak != "") != (p.trag != nil) && p.istek == "" && !p.nikadPrazno {
			t.Errorf("%s: tablica čiji se redak miče mora reći što se o njemu bilježi", p.tablica)
		}
	}
	for tablica := range uBazi {
		if imaPravilo[tablica] == (bezPopravkaVremena[tablica] != "") {
			t.Errorf("%s ima stupac s vremenom; mora biti ili u tabliceVremena ili među iznimkama", tablica)
		}
	}
	for tablica := range bezPopravkaVremena {
		if tablica != "data_fixups" && len(uBazi[tablica]) == 0 {
			t.Errorf("iznimka %s nema stupac s vremenom", tablica)
		}
	}
}

// tekstRetka je redak površine sa svakim stupcem kako piše u bazi
func tekstRetka(t *testing.T, c *cvor, tablica, kljuc, id string) map[string]string {
	t.Helper()
	stupci, err := idsOf(ctxRaz, c.db, `SELECT name FROM pragma_table_info(?)`, tablica)
	nuzno(t, err)
	out := map[string]string{}
	for _, s := range stupci {
		var v sql.NullString
		err := c.db.QueryRow(`SELECT CAST(`+s+` AS TEXT) FROM `+tablica+` WHERE `+kljuc+` = ?`, id).Scan(&v)
		if err == sql.ErrNoRows {
			return nil
		}
		nuzno(t, err)
		// isto vrijeme u bazi piše na više načina
		if kad, err := time.Parse(time.RFC3339Nano, v.String); err == nil {
			v.String = kad.UTC().String()
		}
		out[s] = v.String
	}
	return out
}

// pokvariVremena upisuje vrijeme los u stupce retka
func pokvariVremena(t *testing.T, c *cvor, p tablicaVremena, id string, los time.Time, stupci ...string) {
	t.Helper()
	for _, s := range stupci {
		res, err := c.db.Exec(`UPDATE `+p.tablica+` SET `+s+` = ? WHERE `+p.stupacKljuca()+` = ?`, los, id)
		nuzno(t, err)
		if n, err := res.RowsAffected(); err != nil || n == 0 {
			t.Fatalf("%s.%s: nema retka %s", p.tablica, s, id)
		}
	}
}

// pokreniPopravak je ono što program radi pri pokretanju
func pokreniPopravak(t *testing.T, c *cvor) string {
	t.Helper()
	p, err := PopraviNecitljivaVremena(ctxRaz, c.db, c.rec)
	nuzno(t, err)
	_, err = ReplaySurface(ctxRaz, c.db, c.rec)
	nuzno(t, err)
	_, err = ObnoviPovrsinu(ctxRaz, c.db, c.rec)
	nuzno(t, err)
	return p.String()
}

// uzNemogucuIzmjenu je verzija s vremenom izmjene u sadržaju koje se ne da
// pročitati
func uzNemogucuIzmjenu(t *testing.T, v ledger.Version) ledger.Version {
	t.Helper()
	v.Payload = zamijeniPolje(t, v.Payload, "updated_at", nemoguceVrijeme)
	return v
}

// bezIspravneVerzije kvari vrijeme nastanka svih verzija zapisa u knjizi
func bezIspravneVerzije(t *testing.T, c *cvor, entitet, id string) {
	t.Helper()
	_, err := c.db.Exec(`UPDATE record_versions SET created_at = ? WHERE entity = ? AND entity_id = ?`, godina10000, entitet, id)
	nuzno(t, err)
}

func praviloZa(t *testing.T, tablica string) tablicaVremena {
	t.Helper()
	i := slices.IndexFunc(tabliceVremena, func(p tablicaVremena) bool { return p.tablica == tablica })
	if i < 0 {
		t.Fatalf("nema pravila za %s", tablica)
	}
	return tabliceVremena[i]
}

// Zapis svake tablice kojem se nijedno vrijeme ne da pročitati nakon
// pokretanja je isti kao prije kvara, stupac po stupac, kad knjiga ima
// ispravnu verziju.
func TestPopravakVremenaIzIspravneVerzije(t *testing.T) {
	zaSlucajeveRazmjene(t)
	pokriveno := map[string]bool{"section_stations": true, "section_structures": true, "section_territories": true}
	for _, s := range slucajeviRazmjene() {
		if bezPopravkaVremena[s.tablica] != "" || !slices.ContainsFunc(tabliceVremena, func(p tablicaVremena) bool { return p.tablica == s.tablica }) {
			continue
		}
		pokriveno[s.tablica] = true
		p := praviloZa(t, s.tablica)
		if p.stupacKljuca() != s.kljuc {
			t.Errorf("%s: ključ je %s", s.tablica, s.kljuc)
		}
		for ime, los := range map[string]time.Time{"godina 10000": godina10000, "godina 0": godina0} {
			t.Run(s.tablica+"/"+ime, func(t *testing.T) {
				sNedovrsenima(t)
				a, c := noviCvor(t, "ured"), noviCvor(t, "server")
				s.napravi(t, a)
				id := jedinoIzKnjige(t, a, s.entitet)
				posalji(t, a, c)
				prije := tekstRetka(t, c, s.tablica, s.kljuc, id)
				top, err := c.rec.Latest(ctxRaz, s.entitet, id)
				nuzno(t, err)
				losa := *top
				losa.VersionID, losa.CreatedAt = noviVid(t), los
				izravnoUKnjigu(t, c.db, losa)
				pokvariVremena(t, c, p, id, los, p.sviStupci()...)
				verzija := brojRedaka(t, c.db, `SELECT count(*) FROM record_versions`)

				opis := pokreniPopravak(t, c)
				if !strings.Contains(opis, s.tablica+" 1") {
					t.Errorf("opis za dnevnik: %q", opis)
				}
				poslije := tekstRetka(t, c, s.tablica, s.kljuc, id)
				if p.nikadPrazno && prije["last_login_at"] == "" {
					// prijava koje u verziji nema: dovoljno je da nije prazna
					if poslije["last_login_at"] == "" {
						t.Error("zadnja prijava je prazna")
					}
					delete(prije, "last_login_at")
					delete(poslije, "last_login_at")
				}
				bezIzracunatogIsteka(t, prije, poslije)
				if !maps.Equal(prije, poslije) {
					t.Errorf("prije kvara:\n%v\nnakon popravka:\n%v", prije, poslije)
				}
				if n := brojRedaka(t, c.db, `SELECT count(*) FROM record_versions`); n != verzija {
					t.Errorf("popravak je upisao verziju u knjigu")
				}
			})
		}
	}
	for _, p := range tabliceVremena {
		if !pokriveno[p.tablica] {
			t.Errorf("%s nije ispitana", p.tablica)
		}
	}
}

// Bez ispravne verzije redak ostaje, a vrijeme je iz oznake verzije; nikad
// nije prazno. Miče se samo zapis kojem se ne zna trenutak, i dnevni list.
func TestPopravakVremenaBezIspravneVerzije(t *testing.T) {
	zaSlucajeveRazmjene(t)
	for _, s := range slucajeviRazmjene() {
		if !slices.ContainsFunc(tabliceVremena, func(p tablicaVremena) bool { return p.tablica == s.tablica }) {
			continue
		}
		p := praviloZa(t, s.tablica)
		t.Run(s.tablica, func(t *testing.T) {
			sNedovrsenima(t)
			c := noviCvor(t, "ured")
			s.napravi(t, c)
			id := jedinoIzKnjige(t, c, s.entitet)
			top, err := c.rec.Latest(ctxRaz, s.entitet, id)
			nuzno(t, err)
			prije := tekstRetka(t, c, s.tablica, s.kljuc, id)
			bezIspravneVerzije(t, c, s.entitet, id)
			pokvariVremena(t, c, p, id, godina10000, p.sviStupci()...)
			pokreniPopravak(t, c)
			poslije := tekstRetka(t, c, s.tablica, s.kljuc, id)
			if nosiPrava(s.entitet) {
				// o računu i dužnosti odlučuje i verzija kojoj je nečitljivo
				// samo vrijeme nastanka, pa je sve kako u njoj piše
				if poslije["last_login_at"] == "" && p.nikadPrazno {
					t.Error("zadnja prijava je prazna")
				}
				delete(prije, "last_login_at")
				delete(poslije, "last_login_at")
				bezIzracunatogIsteka(t, prije, poslije)
				if !maps.Equal(prije, poslije) {
					t.Errorf("prije kvara:\n%v\nnakon popravka:\n%v", prije, poslije)
				}
				return
			}
			if p.trenutak != "" {
				if poslije != nil {
					t.Errorf("redak bez trenutka je ostao: %v", poslije)
				}
				return
			}
			oznaka := time.Unix(uuid.MustParse(top.VersionID).Time().UnixTime()).UTC().String()
			for stupac, v := range prije {
				switch {
				case slices.Contains(strings.Fields(p.istek), stupac):
					if v := poslije[stupac]; v == "" || v > time.Now().UTC().String() {
						t.Errorf("%s: istek nije prošao: %q", stupac, v)
					}
				case slices.Contains(strings.Fields(p.mjesni), stupac), slices.Contains(strings.Fields(p.stupci), stupac):
					if poslije[stupac] != oznaka {
						t.Errorf("%s: %q, a oznaka verzije kaže %q", stupac, poslije[stupac], oznaka)
					}
				case poslije[stupac] != v:
					t.Errorf("%s se promijenio: %q, prije %q", stupac, poslije[stupac], v)
				}
			}
		})
	}
}

// Vremena veza dionice dolaze iz dionice, i kad dionica nema ispravnu verziju
func TestPopravakVremenaVezaDionice(t *testing.T) {
	for _, tablica := range []string{"section_stations", "section_structures", "section_territories"} {
		c := noviCvor(t, "ured")
		druga := map[string]string{
			"section_stations":    `INSERT INTO section_stations (section_code, station_id, created_at) VALUES (?, '` + osnovaLetva.String() + `', ?)`,
			"section_structures":  `INSERT INTO section_structures (section_code, structure_id, created_at) VALUES (?, 'objekt', ?)`,
			"section_territories": `INSERT INTO section_territories (id, section_code, county_id, municipality_id, created_at) VALUES ('t', ?, 901, 9011, ?)`,
		}[tablica]
		_, err := c.db.Exec(`PRAGMA foreign_keys = OFF`)
		nuzno(t, err)
		_, err = c.db.Exec(druga, osnovaDionica, godina10000)
		nuzno(t, err)
		if _, err := PopraviNecitljivaVremena(ctxRaz, c.db, c.rec); err != nil {
			t.Fatal(err)
		}
		if n := brojRedaka(t, c.db, `SELECT count(*) FROM `+tablica+` WHERE `+ledger.UvjetVremena("created_at")); n != 1 {
			t.Errorf("%s: čitljivih redaka %d", tablica, n)
		}
	}
}

// racunIDuznost upisuje račun i privremenu dužnost kojima se vremena ne daju
// pročitati, bez ijedne ispravne verzije u knjizi
func racunIDuznost(t *testing.T, c *cvor, rok any) (racun, duznost string) {
	t.Helper()
	racun, duznost = uuid.Must(uuid.NewV7()).String(), uuid.Must(uuid.NewV7()).String()
	_, err := c.db.Exec(`INSERT INTO users (id, username, password_hash, full_name, org_type, is_global_admin, last_login_at, created_at, updated_at)
		VALUES (?, 'iva', 'sazetak', 'Iva Ivić', 'HRVATSKE_VODE', 1, ?, ?, ?)`, racun, godina10000, godina0, vrijemePunila)
	nuzno(t, err)
	_, err = c.db.Exec(`INSERT INTO duties (id, user_id, title, role, scope_type, is_temporary, istece_s_obranom, created_at, expires_at, rok, is_active)
		VALUES (?, ?, 'Zamjena', ?, ?, 1, 1, ?, ?, ?, 1)`, duznost, racun, models.RoleNationalDeputy, models.ScopeAll, vrijemePunila, godina10000, rok)
	nuzno(t, err)
	return racun, duznost
}

// Račun i dužnost s nečitljivim vremenom ne zaustavljaju primjenu primljenog.
// Račun ostaje s istim pravima i lozinkom i ne može se obrisati kao onaj koji
// se nikad nije prijavio, a dužnost je istekla i sama se ne produljuje.
func TestPopravakVremenaRacunaIDuznosti(t *testing.T) {
	for ime, rok := range map[string]any{"bez zadanog dana": nil, "zadani dan u budućnosti": time.Now().AddDate(1, 0, 0).UTC(), "zadani dan nečitljiv": godina0} {
		t.Run(ime, func(t *testing.T) {
			sNedovrsenima(t)
			c := noviCvor(t, "ured")
			racun, duznost := racunIDuznost(t, c, rok)
			pokreniPopravak(t, c)

			korisnici := NewUserRepository(c.db, c.rec)
			u, err := korisnici.GetUserByID(uuid.MustParse(racun))
			nuzno(t, err)
			if u == nil || !u.IsGlobalAdmin || !u.IsActive || u.PasswordHash != "sazetak" || u.LastLoginAt == nil || !u.UpdatedAt.Equal(vrijemePunila) {
				t.Errorf("račun nakon popravka: %+v", u)
			}
			d, err := korisnici.GetDuty(uuid.MustParse(duznost))
			nuzno(t, err)
			if d.ExpiresAt == nil || d.Rok == nil || !d.ExpiresAt.Equal(*d.Rok) || !d.ExpiresAt.Before(time.Now()) {
				t.Errorf("dužnost nije istekla: istek %v, zadani dan %v", d.ExpiresAt, d.Rok)
			}
			popis, err := PopravljenaVremena(ctxRaz, c.db)
			nuzno(t, err)
			if len(popis) != 2 || !popis[0].Racun() || popis[0].Tko != "Iva Ivić" || popis[0].Stanje != PopravljenoVrijedi ||
				!popis[1].Duznost() || popis[1].RacunID != racun || popis[1].Vrijednost != "Zamjena" || popis[1].Stanje != PopravljenoIsteklo {
				t.Errorf("obavijest: %+v", popis)
			}
			// iduća razmjena donese novu izmjenu istog računa
			novi := *u
			novi.FullName = "Iva Horvat"
			nuzno(t, primiPaket(t, c, verzijaZa(t, EntityUsers, racun, noviVid(t), novi)))
			if u, err := korisnici.GetUserByID(novi.ID); err != nil || u.FullName != "Iva Horvat" {
				t.Errorf("izmjena primljena razmjenom nije na površini: %+v (%v)", u, err)
			}
		})
	}
}

// Ispravna verzija dužnosti ne vraća globalnu upravu mimo potvrde: dužnost
// ostaje istekla i čeka
func TestPopravakVremenaNeVracaPravaMimoPotvrde(t *testing.T) {
	sNedovrsenima(t)
	c := noviCvor(t, "ured")
	racun, duznost := racunIDuznost(t, c, nil)
	v := verzijaZa(t, EntityDuties, duznost, noviVid(t), models.Duty{ID: uuid.MustParse(duznost), UserID: uuid.MustParse(racun), Title: "Zamjena",
		Role: models.RoleNationalDeputy, ScopeType: models.ScopeAll, IsTemporary: true, IsActive: true, CreatedAt: vrijemePunila})
	_, err := c.rec.Apply(ctxRaz, []ledger.Version{v})
	nuzno(t, err)
	pokreniPopravak(t, c)
	d, err := NewUserRepository(c.db, c.rec).GetDuty(uuid.MustParse(duznost))
	nuzno(t, err)
	if d.ExpiresAt == nil || !d.ExpiresAt.Before(time.Now()) {
		t.Errorf("dužnost je vraćena bez potvrde: istek %v", d.ExpiresAt)
	}
	popis, err := PopravljenaVremena(ctxRaz, c.db)
	nuzno(t, err)
	if len(popis) != 2 || popis[1].Stanje != PopravljenoCeka {
		t.Errorf("obavijest ne kaže da dužnost čeka potvrdu: %+v", popis)
	}
}

// Ručno upisano bez trenutka navodi se pojedinačno: letva, vrijednost, tko i
// vrijeme kako piše. Automatsko se samo broji.
func TestPopravakVremenaBiljeziRucnoUpisano(t *testing.T) {
	c := noviCvor(t, "ured")
	const kad = "2026-01-01 00:00:00"
	los := godina10000.String()
	for _, x := range []struct {
		upit string
		args []any
	}{
		{`INSERT INTO readings (id, station_id, measured_at, level_cm, temp_c, source, user_id, note, created_at, updated_at)
			VALUES ('rucno', 'proba-letva', ?, 142, 6.5, 'RUČNO', ?, 'uz led', ?, ?)`, []any{los, osnovaKorisnik.String(), kad, kad}},
		{`INSERT INTO readings (id, station_id, measured_at, level_cm, source, created_at, updated_at)
			VALUES ('automatsko', 'proba-letva', ?, 150, 'AUTOMATSKI', ?, ?)`, []any{los, kad, kad}},
		{`INSERT INTO arhiva_ispravci (id, letva, velicina, korak, vrijeme, vrijednost, razlog, ispravio, created_at, updated_at)
			VALUES ('ispravak', 'proba-letva', 'vodostaj', 'satni', ?, 120.5, 'krivo prepisano', ?, ?, ?)`, []any{los, osnovaKorisnik.String(), kad, kad}},
		{`INSERT INTO arhiva_biljeske (id, letva, velicina, korak, vrijeme, tekst, tko, created_at, updated_at)
			VALUES ('biljeska', 'nepoznata', 'vodostaj', 'satni', ?, 'vrh vala', 'Ana', ?, ?)`, []any{los, kad, kad}},
		{`INSERT INTO kvarovi_uredjaja (id, letva, od, razlog, oznacio, oznacio_id, created_at, updated_at)
			VALUES ('kvar', 'proba-letva', ?, 'nema napajanja', 'Ana', '', ?, ?)`, []any{los, kad, kad}},
	} {
		_, err := c.db.Exec(x.upit, x.args...)
		nuzno(t, err)
	}
	opis := pokreniPopravak(t, c)
	if !strings.Contains(opis, "readings 2 (rucno)") || strings.Contains(opis, "142") || strings.Contains(opis, "Proba") {
		t.Errorf("dnevnik mora imati broj i oznaku ručnog zapisa, bez imena i vrijednosti: %q", opis)
	}
	popis, err := PopravljenaVremena(ctxRaz, c.db)
	nuzno(t, err)
	var dobiveno []string
	for _, p := range popis {
		dobiveno = append(dobiveno, strings.Join([]string{p.Zapis, p.Letva, p.Vrijednost, p.Tko, p.Stanje}, "|"))
		if p.Vrijeme != los {
			t.Errorf("%s: vrijeme %q", p.Zapis, p.Vrijeme)
		}
	}
	if want := []string{
		"biljeska|nepoznata|bilješka: vrh vala|Ana|nema",
		"ispravak|Proba|ispravak vodostaj: 120,5; krivo prepisano|Proba Probić|nema",
		"kvar|Proba|kvar uređaja: nema napajanja|Ana|nema",
		"rucno|Proba|vodostaj 142 cm; temperatura 6,5 °C; uz led|Proba Probić|nema",
	}; !slices.Equal(dobiveno, want) {
		t.Errorf("popis:\n%s", strings.Join(dobiveno, "\n"))
	}
	nuzno(t, PotvrdiPopravljenaVremena(ctxRaz, c.db))
	if popis, err := PopravljenaVremena(ctxRaz, c.db); err != nil || len(popis) != 0 {
		t.Errorf("nakon potvrde: %v (%v)", popis, err)
	}
	if n := brojRedaka(t, c.db, `SELECT count(*) FROM popravljena_vremena`); n != 4 {
		t.Errorf("trag je nestao iz baze: %d", n)
	}
}

// Ručno očitanje kojem knjiga ima raniji ispravan upis vraća se na njega, a
// obavijest ipak kaže što je bilo upisano zadnje
func TestPopravakVremenaVracaRanijeOcitanje(t *testing.T) {
	c := noviCvor(t, "ured")
	id := uuid.Must(uuid.NewV7())
	cm := 140
	rd := models.Reading{ID: id, StationID: "proba-letva", MeasuredAt: vrijemePunila, LevelCm: &cm, Source: models.ReadingSourceManual,
		CreatedAt: vrijemePunila, UpdatedAt: vrijemePunila}
	nuzno(t, primiPaket(t, c, verzijaZa(t, EntityReadings, id.String(), noviVid(t), rd)))
	_, err := c.db.Exec(`UPDATE readings SET measured_at = ?, level_cm = 150`, godina10000)
	nuzno(t, err)
	pokreniPopravak(t, c)
	if n := vodostajNa(t, c, id); n != 140 {
		t.Errorf("vodostaj %d", n)
	}
	popis, err := PopravljenaVremena(ctxRaz, c.db)
	if err != nil || len(popis) != 1 || popis[0].Vrijednost != "vodostaj 150 cm" || popis[0].Stanje != PopravljenoVrijedi {
		t.Errorf("obavijest: %+v (%v)", popis, err)
	}
}

// Vrijeme kojeg u ispravnoj verziji nema ostaje prazno, osim na računu, gdje
// bi prazna prijava značila da se račun smije obrisati
func TestPopravakVremenaKojegUVerzijiNema(t *testing.T) {
	c := noviCvor(t, "ured")
	racun := uuid.Must(uuid.NewV7())
	u := models.User{ID: racun, Username: "iva", FullName: "Iva Ivić", OrgType: "HRVATSKE_VODE", IsActive: true, CreatedAt: vrijemePunila, UpdatedAt: vrijemePunila}
	epizoda := uuid.Must(uuid.NewV7())
	e := models.DefenseEpisode{ID: epizoda, SectionCode: osnovaDionica, StartedAt: vrijemePunila, CreatedAt: vrijemePunila, UpdatedAt: vrijemePunila}
	nuzno(t, primiPaket(t, c, verzijaZa(t, EntityUsers, racun.String(), noviVid(t), u), verzijaZa(t, EntityEpisodes, epizoda.String(), noviVid(t), e)))
	pokvariVremena(t, c, praviloZa(t, EntityUsers), racun.String(), godina10000, "last_login_at")
	pokvariVremena(t, c, praviloZa(t, EntityEpisodes), epizoda.String(), godina10000, "ended_at")
	pokreniPopravak(t, c)
	if v := tekstRetka(t, c, EntityUsers, "id", racun.String())["last_login_at"]; v == "" {
		t.Error("zadnja prijava je prazna")
	}
	if v := tekstRetka(t, c, EntityEpisodes, "id", epizoda.String())["ended_at"]; v != "" {
		t.Errorf("epizoda koja traje dobila je kraj %q", v)
	}
}

// Oznaka verzije iz budućnosti nije vrijeme; tada vrijedi trenutak popravka
func TestPopravakVremenaOznakaIzBuducnosti(t *testing.T) {
	for _, oznaka := range []string{"ffffffff-ffff-7000-8000-000000000000", "~", ""} {
		c := noviCvor(t, "ured")
		pocetak := time.Now().Add(-time.Second)
		if oznaka != "" {
			_, err := c.db.Exec(`INSERT INTO record_versions (version_id, entity, entity_id, node_id, archived, payload, created_at, schema_version, channel)
				VALUES (?, 'stations', ?, 'b', 0, '{}', ?, 1, '')`, oznaka, osnovaLetva.String(), godina10000)
			nuzno(t, err)
		}
		pokvariVremena(t, c, praviloZa(t, EntityStations), osnovaLetva.String(), godina10000, "created_at")
		_, err := PopraviNecitljivaVremena(ctxRaz, c.db, c.rec)
		nuzno(t, err)
		var kad time.Time
		nuzno(t, c.db.QueryRow(`SELECT created_at FROM stations WHERE id = ?`, osnovaLetva.String()).Scan(&kad))
		if kad.Before(pocetak) || kad.After(time.Now()) {
			t.Errorf("oznaka %q: vrijeme %v", oznaka, kad)
		}
	}
}

// Očitanja se pregledaju jednom, a male tablice pri svakom pokretanju. Greška
// u jednoj tablici ne zaustavlja ostale, ali se tada sve ponovi.
func TestPopravakVremenaIdeJednom(t *testing.T) {
	c := noviCvor(t, "ured")
	ocitanje := func(id string) {
		_, err := c.db.Exec(`INSERT INTO readings (id, station_id, measured_at, source, created_at, updated_at) VALUES (?, 'proba-letva', ?, 'AUTOMATSKI', ?, ?)`,
			id, godina10000, vrijemePunila, vrijemePunila)
		nuzno(t, err)
	}
	stanica := func() bool {
		return brojRedaka(t, c.db, `SELECT count(*) FROM stations WHERE NOT (`+ledger.UvjetVremena("created_at")+`)`) == 0
	}
	pokvari := func() {
		pokvariVremena(t, c, praviloZa(t, EntityStations), osnovaLetva.String(), godina10000, "created_at")
	}
	pokvari()
	_, err := c.db.Exec(`ALTER TABLE users RENAME TO users_sklonjeno`)
	nuzno(t, err)
	if _, err := PopraviNecitljivaVremena(ctxRaz, c.db, c.rec); err == nil || !strings.Contains(err.Error(), "vremena u users") || !stanica() {
		t.Errorf("greška %v, letva popravljena %v", err, stanica())
	}
	_, err = c.db.Exec(`ALTER TABLE users_sklonjeno RENAME TO users`)
	nuzno(t, err)
	pokvari()
	if p, err := PopraviNecitljivaVremena(ctxRaz, c.db, c.rec); err != nil || p.String() != "stations 1" || !stanica() {
		t.Errorf("popravak nakon greške nije ponovljen: %q (%v)", p, err)
	}
	pokvari()
	ocitanje("kasnije")
	if p, err := PopraviNecitljivaVremena(ctxRaz, c.db, c.rec); err != nil || p.String() != "stations 1" || !stanica() {
		t.Errorf("mala tablica mora se pregledati pri svakom pokretanju, a očitanja jednom: %q (%v)", p, err)
	}
	if p, err := PopraviNecitljivaVremena(ctxRaz, c.db, c.rec); err != nil || p.String() != "" {
		t.Errorf("popravak bez posla: %q (%v)", p, err)
	}
	_, err = c.db.Exec(`ALTER TABLE data_fixups RENAME COLUMN name TO x`)
	nuzno(t, err)
	if _, err := PopraviNecitljivaVremena(ctxRaz, c.db, c.rec); err == nil || errors.Is(err, ErrNastanakNijePopravljen) {
		t.Errorf("greška čitanja oznake: %v", err)
	}
}

// duznostUprave je verzija privremene dužnosti zamjenika koja nema kraja
func duznostUprave(t *testing.T, racun, id, naziv string) ledger.Version {
	t.Helper()
	return verzijaZa(t, EntityDuties, id, noviVid(t), models.Duty{ID: uuid.MustParse(id), UserID: uuid.MustParse(racun), Title: naziv,
		Role: models.RoleNationalDeputy, ScopeType: models.ScopeAll, IsTemporary: true, IsticeSObranom: true, IsActive: true, CreatedAt: vrijemePunila})
}

// Računalo s ključem mreže istek koji je upisao popravak ne potpisuje kao
// stanje mreže: dužnost čeka potvrdu, a obavijest kaže čija je.
func TestPopravakVremenaNePotpisujeIstek(t *testing.T) {
	m := novaMrezaBezPrijelaza(t)
	c := m.kljucem
	racun, duznost := racunIDuznost(t, c, nil)
	v := duznostUprave(t, racun, duznost, "Zamjena")
	_, err := c.rec.Apply(ctxRaz, []ledger.Version{v})
	nuzno(t, err)
	pokreniPopravak(t, c)
	_, err = PotpisiStanjePrava(ctxRaz, c.db, c.rec, m.potpis)
	nuzno(t, err)
	if p := potvrdeUKnjizi(t, c, duznost); len(p) != 0 {
		t.Errorf("popravljena dužnost je potpisana: %+v", p)
	}
	if imaRedak(t, c, "duties", duznost) {
		t.Error("dužnost je na površini bez potvrde")
	}
	popis, err := PopravljenaVremena(ctxRaz, c.db)
	nuzno(t, err)
	if len(popis) != 2 || popis[1].Stanje != PopravljenoCeka || popis[1].Tko != "Iva Ivić" || popis[1].Vrijednost != "Zamjena" {
		t.Errorf("obavijest ne kaže čija dužnost čeka potvrdu: %+v", popis)
	}
}

// Račun jedinog globalnog administratora i njegova dužnost ostaju, s istim
// pravima, i kad se nijedna njihova verzija u knjizi ne da pročitati: na
// računalu s ključem mreže prije i poslije prijelaza i na drugom računalu.
func TestPopravakVremenaNeMiceRacunAdministratora(t *testing.T) {
	for _, prijelaz := range []bool{true, false} {
		for _, uSadrzaju := range []bool{true, false} {
			for i := range 2 {
				m := novaMrezaBezPrijelaza(t, laptopMreze)
				if prijelaz {
					m = novaMreza(t, laptopMreze)
				}
				admin := noviAdmin("staradmin")
				nuzno(t, m.racuni(m.kljucem).CreateUser(&admin, nil))
				d := models.Duty{ID: uuid.New(), UserID: admin.ID, Role: models.RoleNationalDeputy, ScopeType: models.ScopeAll, IsActive: true}
				nuzno(t, m.racuni(m.kljucem).AddDuty(&d))
				posalji(t, m.kljucem, m.ostala[0])
				c := []*cvor{m.kljucem, m.ostala[0]}[i]
				upit, los := `UPDATE record_versions SET created_at = ? WHERE entity IN ('users', 'duties')`, any(godina10000)
				if uSadrzaju {
					upit, los = `UPDATE record_versions SET payload = json_set(payload, '$.created_at', ?) WHERE entity IN ('users', 'duties')`, "0000-06-01T00:00:00Z"
				}
				_, err := c.db.Exec(upit, los)
				nuzno(t, err)
				pokvariVremena(t, c, praviloZa(t, EntityUsers), admin.ID.String(), godina10000, "created_at", "updated_at")
				pokvariVremena(t, c, praviloZa(t, EntityDuties), d.ID.String(), godina10000, "created_at")
				pokreniPopravak(t, c)
				if c == m.kljucem {
					_, err = PotpisiStanjePrava(ctxRaz, c.db, c.rec, m.potpis)
					nuzno(t, err)
				}
				if stupacRacuna(t, c, admin.ID, "is_global_admin") != "1" || !imaRedak(t, c, "duties", d.ID.String()) {
					t.Errorf("%s, prijelaz %v, u sadržaju %v: nema računa ili dužnosti", c.ime, prijelaz, uSadrzaju)
				}
			}
		}
	}
}

// Na površini bez potvrđenih prava ostaje samo zapis čije se verzije ne daju
// pročitati: spomenik, verzija s tuđom oznakom i ispravna ne zadržavaju ga
func TestNecitljivaVerzijaZadrzavaSamoSvojZapis(t *testing.T) {
	c := noviCvor(t, "ured")
	for _, s := range []struct {
		opis    string
		verzije func(ziva, tudja ledger.Version) []ledger.Version
		ima     bool
	}{
		{"bez verzija", func(_, _ ledger.Version) []ledger.Version { return nil }, false},
		{"ispravna", func(ziva, _ ledger.Version) []ledger.Version { return []ledger.Version{ziva} }, false},
		{"tuđa oznaka", func(_, tudja ledger.Version) []ledger.Version {
			return []ledger.Version{uzNemogucuIzmjenu(t, tudja)}
		}, false},
		{"spomenik", func(ziva, _ ledger.Version) []ledger.Version {
			return []ledger.Version{spomenikOd(uzNemogucuIzmjenu(t, ziva))}
		}, false},
		{"nemoguće vrijeme", func(ziva, _ ledger.Version) []ledger.Version {
			return []ledger.Version{uzNemogucuIzmjenu(t, ziva)}
		}, true},
		{"nemoguće vrijeme uz ispravnu", func(ziva, _ ledger.Version) []ledger.Version {
			los := uzNemogucuIzmjenu(t, ziva)
			los.VersionID = noviVid(t)
			return []ledger.Version{ziva, los}
		}, false},
	} {
		id := uuid.NewString()
		ziva := verzijaZa(t, EntityUsers, id, noviVid(t), map[string]string{"id": id})
		tudja := verzijaZa(t, EntityUsers, id, noviVid(t), map[string]string{"id": uuid.NewString()})
		for _, v := range s.verzije(ziva, tudja) {
			izravnoUKnjigu(t, c.db, v)
		}
		nuzno(t, uTransakciji(t, c, func(tx *sql.Tx) error {
			ima, err := samoNecitljiveTx(ctxRaz, tx, EntityUsers, id)
			if ima != s.ima {
				t.Errorf("%s: %v", s.opis, ima)
			}
			return err
		}))
	}
}

// Greška usred popravka vraća cijelu tablicu: ni zapis ni trag nisu
// promijenjeni, a popravak se ponovi pri sljedećem pokretanju
func TestPopravakVremenaGreskaVracaTablicu(t *testing.T) {
	for opis, kvar := range map[string][2]string{
		"upis dužnosti":     {`CREATE TRIGGER kvar BEFORE UPDATE ON duties BEGIN SELECT RAISE(ABORT, 'kvar'); END`, `DROP TRIGGER kvar`},
		"brisanje očitanja": {`CREATE TRIGGER kvar BEFORE DELETE ON readings BEGIN SELECT RAISE(ABORT, 'kvar'); END`, `DROP TRIGGER kvar`},
		"trag":              {`ALTER TABLE popravljena_vremena RENAME TO sklonjeno`, `ALTER TABLE sklonjeno RENAME TO popravljena_vremena`},
	} {
		c := noviCvor(t, "ured")
		_, duznost := racunIDuznost(t, c, nil)
		_, err := c.db.Exec(`INSERT INTO readings (id, station_id, measured_at, level_cm, source, created_at, updated_at)
			VALUES ('rucno', 'proba-letva', ?, 142, 'RUČNO', ?, ?)`, godina10000, vrijemePunila, vrijemePunila)
		nuzno(t, err)
		_, err = c.db.Exec(kvar[0])
		nuzno(t, err)
		if _, err := PopraviNecitljivaVremena(ctxRaz, c.db, c.rec); err == nil {
			t.Errorf("%s: greška nije javljena", opis)
		}
		_, err = c.db.Exec(kvar[1])
		nuzno(t, err)
		if n := brojRedaka(t, c.db, `SELECT count(*) FROM popravljena_vremena p WHERE EXISTS (SELECT 1 FROM duties WHERE id = p.zapis AND NOT (`+
			ledger.UvjetVremena("expires_at")+`)) OR EXISTS (SELECT 1 FROM readings WHERE id = p.zapis)`); n != 0 {
			t.Errorf("%s: ostao je trag popravka koji nije proveden", opis)
		}
		p, err := PopraviNecitljivaVremena(ctxRaz, c.db, c.rec)
		if err != nil || p.String() == "" || imaRedak(t, c, "readings", "rucno") {
			t.Errorf("%s: popravak nije ponovljen: %q (%v)", opis, p, err)
		}
		if d, err := NewUserRepository(c.db, c.rec).GetDuty(uuid.MustParse(duznost)); err != nil || d.ExpiresAt == nil {
			t.Errorf("%s: dužnost %+v (%v)", opis, d, err)
		}
	}
}

// Kad se vrijeme u knjizi ne da popraviti, tablice se ne diraju, a greška
// kaže da se s pokretanjem ne smije nastaviti. Poslije se popravi sve.
func TestPopravakNastankaGreskaZaustaviPopravak(t *testing.T) {
	c := noviCvor(t, "ured")
	racun, _ := racunIDuznost(t, c, nil)
	v := verzijaZa(t, EntityUsers, racun, noviVid(t), map[string]string{"id": racun})
	v.CreatedAt = godina10000
	izravnoUKnjigu(t, c.db, v)
	pokvariVremena(t, c, praviloZa(t, EntityStations), osnovaLetva.String(), godina10000, "created_at")
	lose := func() int {
		return brojRedaka(t, c.db, `SELECT count(*) FROM stations WHERE NOT (`+ledger.UvjetVremena("created_at")+`)`)
	}
	_, err := c.db.Exec(`CREATE TRIGGER kvar BEFORE UPDATE ON record_versions BEGIN SELECT RAISE(ABORT, 'kvar'); END`)
	nuzno(t, err)
	if p, err := PopraviNecitljivaVremena(ctxRaz, c.db, c.rec); !errors.Is(err, ErrNastanakNijePopravljen) || p.String() != "" || lose() != 1 {
		t.Errorf("popravak %q, letvi s lošim vremenom %d (%v)", p, lose(), err)
	}
	_, err = c.db.Exec(`DROP TRIGGER kvar`)
	nuzno(t, err)
	if _, err := PopraviNecitljivaVremena(ctxRaz, c.db, c.rec); err != nil || lose() != 0 {
		t.Errorf("poslije kvara: letvi s lošim vremenom %d (%v)", lose(), err)
	}
}

// O zapisu s nečitljivim verzijama odlučuje knjiga kad ima ispravnu verziju
// ili potpisano brisanje; inače zapis ostaje na površini
func TestNecitljivZapisMiceSamoOdlukaIzKnjige(t *testing.T) {
	c := noviCvor(t, "ured")
	racun, _ := racunIDuznost(t, c, nil)
	_, err := PopraviNecitljivaVremena(ctxRaz, c.db, c.rec)
	nuzno(t, err)
	bezIspravneVerzije(t, c, EntityUsers, racun)
	verzija := verzijaZa(t, EntityUsers, racun, noviVid(t), map[string]string{"id": racun})
	losa := uzNemogucuIzmjenu(t, verzija)
	izravnoUKnjigu(t, c.db, losa)
	odbijanje := func(oznaka string) odlukeZapisa {
		return odlukeZapisa{odbijanja: map[string]razmjena.PotvrdaPrava{oznaka: {}}}
	}
	for _, s := range []struct {
		opis   string
		stanje stanjePrava
		makni  bool
	}{
		{"samo nečitljive verzije", stanjePrava{}, false},
		{"potpisano brisanje", stanjePrava{prava: pravaObrisanog}, true},
		{"odbijena ranija verzija", stanjePrava{zadnja: &losa, odluke: odbijanje("ranija")}, false},
		{"odbijena zadnja verzija", stanjePrava{zadnja: &losa, odluke: odbijanje(losa.VersionID)}, true},
		{"ima ispravnu verziju", stanjePrava{}, true},
	} {
		if s.opis == "ima ispravnu verziju" {
			verzija.VersionID = noviVid(t)
			izravnoUKnjigu(t, c.db, verzija)
		}
		nuzno(t, uTransakciji(t, c, func(tx *sql.Tx) error {
			makni, err := trebaMaknuti(ctxRaz, tx, ogradePrava[EntityUsers], EntityUsers, racun, s.stanje)
			if makni != s.makni {
				t.Errorf("%s: miče se %v", s.opis, makni)
			}
			return err
		}))
	}
}

// Sam popravak, prije obnove površine iz knjige: vrijeme je iz zadnje žive
// verzije i kad je iza nje spomenik, prazno ostaje prazno, a o retku koji
// ostaje nema traga ni oznake u dnevniku
func TestPopravakVremenaPrijeObnove(t *testing.T) {
	c := noviCvor(t, "ured")
	epizoda := uuid.Must(uuid.NewV7())
	e := models.DefenseEpisode{ID: epizoda, SectionCode: osnovaDionica, StartedAt: vrijemePunila, CreatedAt: vrijemePunila, UpdatedAt: vrijemePunila}
	v := verzijaZa(t, EntityEpisodes, epizoda.String(), noviVid(t), e)
	nuzno(t, primiPaket(t, c, v))
	spomenik := spomenikOd(v)
	spomenik.VersionID, spomenik.Payload = noviVid(t), []byte(`{"created_at":"2020-01-01T00:00:00Z"}`)
	izravnoUKnjigu(t, c.db, spomenik)
	pokvariVremena(t, c, praviloZa(t, EntityEpisodes), epizoda.String(), godina10000, "ended_at", "created_at")
	_, err := c.db.Exec(`INSERT INTO readings (id, station_id, measured_at, level_cm, source, created_at, updated_at)
		VALUES ('rucno', 'proba-letva', ?, 142, 'RUČNO', ?, ?)`, vrijemePunila, godina10000, vrijemePunila)
	nuzno(t, err)

	p, err := PopraviNecitljivaVremena(ctxRaz, c.db, c.rec)
	nuzno(t, err)
	if opis := p.String(); !strings.Contains(opis, "readings 1") || strings.Contains(opis, "rucno") || !imaRedak(t, c, "readings", "rucno") {
		t.Errorf("očitanje s ispravnim vremenom mjerenja: %q", opis)
	}
	if n := brojRedaka(t, c.db, `SELECT count(*) FROM popravljena_vremena`); n != 0 {
		t.Errorf("%d redaka u popisu, a ništa nije maknuto", n)
	}
	var kraj *time.Time
	var nastala time.Time
	nuzno(t, c.db.QueryRow(`SELECT ended_at, created_at FROM defense_episodes WHERE id = ?`, epizoda.String()).Scan(&kraj, &nastala))
	if kraj != nil || !nastala.Equal(vrijemePunila) {
		t.Errorf("epizoda: kraj %v, nastala %v", kraj, nastala)
	}
}

// Stupac u mjesnom vremenu dobiva vrijeme u mjesnoj zoni, a ostali u UTC-u
func TestIzvorVremenaCuvaZonuStupca(t *testing.T) {
	stara := time.Local
	t.Cleanup(func() { time.Local = stara })
	time.Local = models.Zagreb
	i := izvor{polja: map[string]json.RawMessage{
		"started_at": json.RawMessage(`"2026-03-10T07:30:00+01:00"`), "created_at": json.RawMessage(`"2026-03-10T07:30:00+01:00"`)}}
	for stupac, ocekivano := range map[string]string{"started_at": "2026-03-10 07:30:00 +0100 CET", "created_at": "2026-03-10 06:30:00 +0000 UTC"} {
		if kad, ok := i.vrijeme(stupac, "started_at ended_at").(time.Time); !ok || kad.String() != ocekivano {
			t.Errorf("%s: %v", stupac, kad)
		}
	}
}

// Kota upisana u m n. J. m. u tragu popravka vremena mora pisati u metrima
// (npr. 143,75 m n. J. m.), a ne kao „14375 cm”; preračunati cm na letvi s
// kotom nule i sirova vrijednost bez jedinice „m” ostaju u cm.
func TestPopravakVremenaKotaUMetrima(t *testing.T) {
	c := noviCvor(t, "ured")
	const kad = "2026-01-01 00:00:00"
	los := godina10000.String()
	for _, x := range []struct {
		upit string
		args []any
	}{
		// Kota bez nule (jedinica='m' i kota_cm=level_cm) + nizvodna kota
		{`INSERT INTO readings (id, station_id, measured_at, level_cm, kota_cm, jedinica, level2_cm, source, created_at, updated_at)
			VALUES ('kota-obje', 'proba-letva', ?, 14375, 14375, 'm', 11250, 'RUČNO', ?, ?)`, []any{los, kad, kad}},
		// Kota na letvi s nulom: na površini je level_cm=375 cm, a kota_cm=14375
		{`INSERT INTO readings (id, station_id, measured_at, level_cm, kota_cm, jedinica, level2_cm, source, created_at, updated_at)
			VALUES ('cm-s-nulom', 'proba-letva', ?, 375, 14375, 'm', 120, 'RUČNO', ?, ?)`, []any{los, kad, kad}},
		// Samo jedinica='m' bez kota_cm (npr. starija baza prije preračuna)
		{`INSERT INTO readings (id, station_id, measured_at, level_cm, jedinica, source, created_at, updated_at)
			VALUES ('samo-jedinica', 'proba-letva', ?, 11200, 'm', 'RUČNO', ?, ?)`, []any{los, kad, kad}},
		// Pokvareni uređaj s velikim brojem bez jedinice 'm' ostaje cm
		{`INSERT INTO readings (id, station_id, measured_at, level_cm, source, user_id, created_at, updated_at)
			VALUES ('bez-jedinice', 'proba-letva', ?, 14375, 'RUČNO', ?, ?, ?)`, []any{los, osnovaKorisnik.String(), kad, kad}},
		// Očitanje bez vodostaja s jedinicom 'm' ne smije dodati prazan vodostaj
		{`INSERT INTO readings (id, station_id, measured_at, jedinica, note, source, created_at, updated_at)
			VALUES ('bez-broja', 'proba-letva', ?, 'm', 'suho', 'RUČNO', ?, ?)`, []any{los, kad, kad}},
	} {
		_, err := c.db.Exec(x.upit, x.args...)
		nuzno(t, err)
	}
	pokreniPopravak(t, c)
	popis, err := PopravljenaVremena(ctxRaz, c.db)
	nuzno(t, err)
	poID := map[string]string{}
	for _, p := range popis {
		poID[p.Zapis] = p.Vrijednost
	}
	for id, zelim := range map[string]string{
		"kota-obje":     "vodostaj 143,75 m n. J. m.; nizvodno 112,50 m n. J. m.",
		"cm-s-nulom":    "vodostaj 375 cm; nizvodno 120 cm",
		"samo-jedinica": "vodostaj 112,00 m n. J. m.",
		"bez-jedinice":  "vodostaj 14375 cm",
		"bez-broja":     "suho",
	} {
		if got := poID[id]; got != zelim {
			t.Errorf("%s: dobiveno %q, želim %q", id, got, zelim)
		}
	}
}
