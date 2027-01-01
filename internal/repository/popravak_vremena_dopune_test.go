package repository

import (
	"bytes"
	"encoding/json"
	"log"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"gocop/internal/ledger"
	"gocop/internal/models"
)

// Trenutak kojem godina u jednoj zoni prelazi rub, a u drugoj ne
var (
	zadnjiSati = time.Date(9999, 12, 31, 20, 0, 0, 0, time.FixedZone("", -3*3600-1800))
	prviSati   = time.Date(1, 1, 1, 0, 30, 0, 0, time.UTC)
)

// Vrijeme za bazu nikad ne prelazi u godinu koja se iz baze ne da pročitati
func TestVrijemeZaBazuNaRubuGodina(t *testing.T) {
	stara := time.Local
	t.Cleanup(func() { time.Local = stara })
	for ime, zona := range map[string]*time.Location{"istočno": models.Zagreb, "zapadno": time.FixedZone("ZAP", -5*3600)} {
		time.Local = zona
		for _, kad := range []time.Time{zadnjiSati, prviSati, prviSati.In(time.FixedZone("", -3600)), prviSati.In(time.FixedZone("ZAP", -3600)), zadnjiSati.In(models.Zagreb)} {
			u := vrijemeZaBazu(kad)
			if !u.Equal(kad) || u.Year() < 1 || u.Year() > 9999 {
				t.Errorf("%s: %v je upisano kao %v", ime, kad, u)
			}
			if z, _ := u.Zone(); z == "" {
				t.Errorf("%s: %v nema ime zone", ime, u)
			}
		}
	}
}

// Popravak dnevnika na rubu godine 9999 daje vrijeme koje se da pročitati
func TestPopravakVremenaNaRubuGodina(t *testing.T) {
	stara := time.Local
	t.Cleanup(func() { time.Local = stara })
	time.Local = models.Zagreb
	c := noviCvor(t, "ured")
	id := uuid.Must(uuid.NewV7())
	j := models.Journal{ID: id.String(), StartedAt: &zadnjiSati, CreatedAt: vrijemePunila, UpdatedAt: vrijemePunila}
	izravnoUKnjigu(t, c.db, verzijaZa(t, EntityJournals, id.String(), noviVid(t), j))
	obnovi(t, c)
	if !imaRedak(t, c, EntityJournals, id.String()) {
		t.Fatal("dnevnika nema na površini")
	}
	pokvariVremena(t, c, praviloZa(t, EntityJournals), id.String(), godina10000, "started_at")
	pokreniPopravak(t, c)
	var kad time.Time
	nuzno(t, c.db.QueryRow(`SELECT started_at FROM journals WHERE id = ?`, id.String()).Scan(&kad))
	if !kad.Equal(zadnjiSati) {
		t.Errorf("početak je %v", kad)
	}
}

// Redak koji se ni nakon popravka ne da pročitati javlja se kao greška, a
// ostali su popravljeni
func TestPopravakVremenaProvjeravaUpisano(t *testing.T) {
	c := noviCvor(t, "ured")
	pokvariVremena(t, c, praviloZa(t, EntityStations), osnovaLetva.String(), godina10000, "created_at")
	_, err := c.db.Exec(`CREATE TRIGGER opet_lose AFTER UPDATE OF created_at ON stations WHEN new.created_at NOT LIKE '10000%'
		BEGIN UPDATE stations SET created_at = '10000-01-01 04:30:00 +0000 UTC' WHERE id = new.id; END`)
	nuzno(t, err)
	p, err := PopraviNecitljivaVremena(ctxRaz, c.db, c.rec)
	if err == nil || !strings.Contains(err.Error(), "ni nakon popravka") || p.String() != "stations 1" {
		t.Errorf("popravak %q, greška %v", p, err)
	}
}

// ocitanjeUKnjizi je verzija ručnog očitanja s vodostajem cm
func ocitanjeUKnjizi(t *testing.T, id uuid.UUID, cm int) ledger.Version {
	t.Helper()
	return verzijaZa(t, EntityReadings, id.String(), noviVid(t), models.Reading{ID: id, StationID: "proba-letva", MeasuredAt: vrijemePunila, LevelCm: &cm,
		Source: models.ReadingSourceManual, CreatedAt: vrijemePunila, UpdatedAt: vrijemePunila})
}

// Ručno očitanje kojem je nečitljivo samo vrijeme upisa ostaje, ali ga obnova
// vraća na raniji upis: na popisu piše što je bilo upisano zadnje. Bez ranije
// ispravne verzije ostaje kako jest i nema što javiti.
func TestPopravakVremenaJavljaRanijiUpis(t *testing.T) {
	for _, ranija := range []bool{true, false} {
		c := noviCvor(t, "ured")
		id := uuid.Must(uuid.NewV7())
		if ranija {
			nuzno(t, primiPaket(t, c, ocitanjeUKnjizi(t, id, 140)))
		}
		nuzno(t, primiPaket(t, c, ocitanjeUKnjizi(t, id, 150)))
		_, err := c.db.Exec(`UPDATE record_versions SET created_at = ? WHERE version_id = (SELECT MAX(version_id) FROM record_versions)`, godina10000)
		nuzno(t, err)
		pokvariVremena(t, c, praviloZa(t, EntityReadings), id.String(), godina10000, "updated_at")
		pokreniPopravak(t, c)
		treba, zapisa := 150, 0
		if ranija {
			treba, zapisa = 140, 1
		}
		if n := vodostajNa(t, c, id); n != treba {
			t.Errorf("ranija verzija %v: vodostaj %d", ranija, n)
		}
		popis, err := PopravljenaVremena(ctxRaz, c.db)
		if err != nil || len(popis) != zapisa {
			t.Fatalf("ranija verzija %v: popis %+v (%v)", ranija, popis, err)
		}
		if ranija && (popis[0].Vrijednost != "vodostaj 150 cm" || popis[0].Stanje != PopravljenoVrijedi || popis[0].Vrijeme != godina10000.String()) {
			t.Errorf("obavijest: %+v", popis[0])
		}
	}
}

// Uvezeno očitanje u kojem je čovjek nešto upisao navodi se pojedinačno, sa
// svime što je u njemu pisalo; pravilo je isto kao za brisanje javnih očitanja
func TestPopravakVremenaTragCovjeka(t *testing.T) {
	c := noviCvor(t, "ured")
	broj := func(n int) *int { return &n }
	slucajevi := map[string]struct {
		rd    models.Reading
		treba string // prazno: ne navodi se
	}{
		"uvoz":      {models.Reading{LevelCm: broj(150)}, ""},
		"izmjereno": {models.Reading{LevelCm: broj(150), Quality: models.QualityMeasured}, ""},
		"bilješka":  {models.Reading{LevelCm: broj(150), Note: "vidio na letvi"}, "vodostaj 150 cm; vidio na letvi"},
		"vrsta":     {models.Reading{LevelCm: broj(150), VrstaBiljeske: "x"}, "vodostaj 150 cm"},
		"kakvoća":   {models.Reading{LevelCm: broj(150), Quality: "PROCIJENJENO"}, "vodostaj 150 cm"},
		"ispravak":  {models.Reading{LevelCm: broj(150)}, "vodostaj 150 cm"},
		"korisnik":  {models.Reading{LevelCm: broj(150), UserID: osnovaKorisnik.String()}, "vodostaj 150 cm"},
		"led":       {models.Reading{Source: models.ReadingSourceManual, Led: models.LedLedohod, LedPosto: broj(30)}, "ledohod 30 %"},
		"samo led":  {models.Reading{Source: models.ReadingSourceManual, Led: models.LedObalni}, "obalni led"},
		"stanica": {models.Reading{Source: models.ReadingSourceManual, StructureState: models.StructureStateIdle, AgHours1: broj(12), AgHours3: broj(7), AgHoursDalje: []*int{nil, broj(4), broj(9)}},
			"stanje: mirovanje; agregat 1: 12 h; agregat 3: 7 h; agregat 5: 4 h; agregat 6: 9 h"},
		"zapornica": {models.Reading{Source: models.ReadingSourceManual, Gate: models.GateOpen, GatePct: broj(40)}, "zapornica otvorena 40 %"},
		"zatvorena": {models.Reading{Source: models.ReadingSourceManual, Gate: models.GateClosed, AgHours2: broj(3)}, "zapornica zatvorena; agregat 2: 3 h"},
	}
	for id, s := range slucajevi {
		if s.rd.Source == "" {
			s.rd.Source = models.ReadingSourceImport
		}
		_, err := c.db.Exec(`INSERT INTO readings (id, station_id, measured_at, level_cm, source, quality, user_id, note, vrsta_biljeske, led, led_posto,
				structure_state, gate, gate_pct, ag_hours_1, ag_hours_2, ag_hours_3, ag_hours_dalje, created_at, updated_at)
			VALUES (?, 'proba-letva', ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`, id, godina10000, s.rd.LevelCm, s.rd.Source, s.rd.Quality, s.rd.UserID, s.rd.Note,
			s.rd.VrstaBiljeske, s.rd.Led, s.rd.LedPosto, s.rd.StructureState, s.rd.Gate, s.rd.GatePct, s.rd.AgHours1, s.rd.AgHours2, s.rd.AgHours3, satiDaljeUTekst(s.rd.AgHoursDalje), vrijemePunila, vrijemePunila)
		nuzno(t, err)
		var trag bool
		nuzno(t, c.db.QueryRow(`SELECT `+tragCovjekaSQL+` FROM readings WHERE id = ?`, id).Scan(&trag))
		if trag != tragCovjeka(s.rd) {
			t.Errorf("%s: pravilo u bazi kaže %v, a u programu %v", id, trag, !trag)
		}
	}
	_, err := c.db.Exec(`INSERT INTO odbacena_ocitanja (id, letva, kad, polje, zabiljezeno, ocitanje) VALUES ('trag', 'station:druga', ?, ?, ?, 'ispravak')`,
		vrijemePunila, models.PoljeIspravakVodostaja, vrijemePunila)
	nuzno(t, err)
	pokreniPopravak(t, c)
	popis, err := PopravljenaVremena(ctxRaz, c.db)
	nuzno(t, err)
	ima := map[string]string{}
	for _, p := range popis {
		ima[p.Zapis] = p.Vrijednost
	}
	for id, s := range slucajevi {
		if ima[id] != s.treba {
			t.Errorf("%s: na popisu piše %q, a treba %q", id, ima[id], s.treba)
		}
	}
}

// Svaka vrijednost koju obrazac nudi ima naziv i na popisu popravljenih
func TestVrijednostOcitanjaImaNazive(t *testing.T) {
	for izraz, oznake := range map[string][]string{"led": models.LedenePojave, "structure_state": models.StructureStates, "gate": models.Gates} {
		for _, o := range oznake {
			if !strings.Contains(vrijednostOcitanja, "WHEN '"+o+"' THEN '") || strings.Contains(vrijednostOcitanja, "WHEN '"+o+"' THEN ''") {
				t.Errorf("%s: %s nema naziv", izraz, o)
			}
		}
	}
}

// Kvar s ispravnim početkom ostaje označen, bez kraja, i na popisu je; kvar
// bez početka miče se
func TestPopravakVremenaKvarBezKraja(t *testing.T) {
	c := noviCvor(t, "ured")
	for id, od := range map[string]time.Time{"ostaje": vrijemePunila, "bez-pocetka": godina0} {
		_, err := c.db.Exec(`INSERT INTO kvarovi_uredjaja (id, letva, od, do_, razlog, oznacio, created_at, updated_at) VALUES (?, 'proba-letva', ?, ?, 'nema napajanja', 'Ana', ?, ?)`,
			id, od, godina10000, vrijemePunila, vrijemePunila)
		nuzno(t, err)
	}
	pokreniPopravak(t, c)
	redak := tekstRetka(t, c, EntityKvaroviUredjaja, "id", "ostaje")
	if redak == nil || redak["do_"] != "" || redak["od"] != vrijemePunila.String() {
		t.Errorf("kvar nakon popravka: %v", redak)
	}
	if imaRedak(t, c, EntityKvaroviUredjaja, "bez-pocetka") {
		t.Error("kvar bez početka je ostao")
	}
	popis, err := PopravljenaVremena(ctxRaz, c.db)
	nuzno(t, err)
	stanja := map[string]string{}
	for _, p := range popis {
		stanja[p.Zapis] = p.Stanje + " " + p.Vrijeme
	}
	if stanja["ostaje"] != PopravljenoBezKraja+" "+godina10000.String() || stanja["bez-pocetka"] != PopravljenoNema+" "+godina0.String() {
		t.Errorf("popis: %v", stanja)
	}
}

// Dnevni list kojem se nijedna verzija ne da pročitati miče se i navodi na
// popisu; onaj koji se složi iz ranije verzije samo se broji
func TestPopravakVremenaDnevnogLista(t *testing.T) {
	c := noviCvor(t, "ured")
	listovi := NewVodocuvarRepository(c.db, c.rec)
	var ids []string
	for i := range 3 {
		l := models.VodocuvarskiList{UserID: osnovaKorisnik.String(), Ime: "Proba Probić", Sektor: "B", AreaID: 16, Datum: time.Date(2026, 3, 10+i, 0, 0, 0, 0, time.UTC)}
		nuzno(t, listovi.Save(ctxRaz, &l))
		ids = append(ids, l.ID)
	}
	maknut, bezDana, slozen := ids[0], ids[1], ids[2]
	bezIspravneVerzije(t, c, EntityVodocuvarski, maknut)
	bezIspravneVerzije(t, c, EntityVodocuvarski, bezDana)
	pokvariVremena(t, c, praviloZa(t, EntityVodocuvarski), maknut, godina10000, "created_at")
	pokvariVremena(t, c, praviloZa(t, EntityVodocuvarski), bezDana, godina10000, "datum")
	pokvariVremena(t, c, praviloZa(t, EntityVodocuvarski), slozen, godina10000, "created_at")
	_, err := c.db.Exec(`UPDATE vodocuvarski_listovi SET user_id = 'x' WHERE id = ?`, bezDana)
	nuzno(t, err)
	popravljeno := []string{maknut, bezDana}
	slices.Sort(popravljeno)
	if opis := pokreniPopravak(t, c); !strings.Contains(opis, "vodocuvarski_listovi 3 (složeno iznova 1; maknuto ") || strings.Contains(opis, slozen) {
		t.Errorf("opis za dnevnik: %q", opis)
	}
	if imaRedak(t, c, EntityVodocuvarski, maknut) || !imaRedak(t, c, EntityVodocuvarski, slozen) {
		t.Error("maknut je krivi list")
	}
	popis, err := PopravljenaVremena(ctxRaz, c.db)
	nuzno(t, err)
	ima := map[string]string{}
	for _, p := range popis {
		if !p.List() {
			t.Errorf("na popisu je i %+v", p)
		}
		ima[p.Zapis] = p.Vrijednost + "|" + p.Tko + "|" + p.Stanje
	}
	if len(ima) != 2 || ima[maknut] != "dnevni list za 10. 3. 2026.|Proba Probić|nema" || ima[bezDana] != "dnevni list|Proba Probić|nema" {
		t.Errorf("popis: %v", ima)
	}
}

// Vrijeme koje se uzima iz oznake uzima se iz oznake zadnje, a ne prve verzije
func TestPopravakVremenaIzZadnjeOznake(t *testing.T) {
	c := noviCvor(t, "ured")
	id := uuid.Must(uuid.NewV7())
	e := models.DefenseEpisode{ID: id, SectionCode: osnovaDionica, StartedAt: vrijemePunila, CreatedAt: vrijemePunila, UpdatedAt: vrijemePunila}
	oznaka := func(kad time.Time) string {
		u := uuid.Must(uuid.NewV7())
		ms := kad.UnixMilli()
		for i := range 6 {
			u[i] = byte(ms >> (40 - 8*i))
		}
		return u.String()
	}
	stara, nova := time.Now().Add(-48*time.Hour).Truncate(time.Millisecond), time.Now().Add(-time.Hour).Truncate(time.Millisecond)
	for _, kad := range []time.Time{stara, nova} {
		izravnoUKnjigu(t, c.db, verzijaZa(t, EntityEpisodes, id.String(), oznaka(kad), e))
	}
	obnovi(t, c)
	bezIspravneVerzije(t, c, EntityEpisodes, id.String())
	pokvariVremena(t, c, praviloZa(t, EntityEpisodes), id.String(), godina10000, "updated_at")
	pokreniPopravak(t, c)
	var kad time.Time
	nuzno(t, c.db.QueryRow(`SELECT updated_at FROM defense_episodes WHERE id = ?`, id.String()).Scan(&kad))
	if !kad.Equal(nova) {
		t.Errorf("vrijeme je %v, a zadnja verzija je od %v", kad, nova)
	}
}

// Verzija čiji sadržaj nije zapis ne zaustavlja popravak: uzima se prethodna,
// a bez nje oznaka zadnje. To piše u dnevniku programa.
func TestPopravakVremenaPreskaceSadrzajKojiNijeZapis(t *testing.T) {
	var zapis bytes.Buffer
	stari := log.Writer()
	log.SetOutput(&zapis)
	t.Cleanup(func() { log.SetOutput(stari) })
	for _, imaPrethodnu := range []bool{true, false} {
		zapis.Reset()
		c := noviCvor(t, "ured")
		racun, _ := racunIDuznost(t, c, nil)
		if imaPrethodnu {
			u := models.User{ID: uuid.MustParse(racun), Username: "iva", FullName: "Iva Ivić", OrgType: "HRVATSKE_VODE", IsActive: true, CreatedAt: vrijemePunila, UpdatedAt: vrijemePunila}
			izravnoUKnjigu(t, c.db, verzijaZa(t, EntityUsers, racun, noviVid(t), u))
		}
		v := verzijaZa(t, EntityUsers, racun, noviVid(t), models.User{})
		v.Payload = json.RawMessage(`[]`)
		izravnoUKnjigu(t, c.db, v)
		if p, err := PopraviNecitljivaVremena(ctxRaz, c.db, c.rec); err != nil || !strings.Contains(p.String(), "users 1") {
			t.Errorf("prethodna %v: popravak %q (%v)", imaPrethodnu, p, err)
		}
		if !strings.Contains(zapis.String(), v.VersionID) {
			t.Errorf("prethodna %v: u dnevniku nema preskočene verzije:\n%s", imaPrethodnu, zapis.String())
		}
		var nastao time.Time
		nuzno(t, c.db.QueryRow(`SELECT created_at FROM users WHERE id = ?`, racun).Scan(&nastao))
		if nastao.Equal(vrijemePunila) != imaPrethodnu {
			t.Errorf("prethodna %v: račun je od %v", imaPrethodnu, nastao)
		}
	}
}

// Od redaka s istom oznakom miče se samo onaj kojem se trenutak ne da pročitati
func TestPopravakVremenaNeMiceIspravanRedakIsteOznake(t *testing.T) {
	c := noviCvor(t, "ured")
	for _, id := range []string{"isti", ""} {
		for _, kad := range []time.Time{vrijemePunila, godina10000} {
			_, err := c.db.Exec(`INSERT INTO odbacena_ocitanja (id, letva, kad, polje, izvor, opis, zabiljezeno) VALUES (?, 'proba-letva', ?, 'vodostaj' || ?, 'x', '1', ?)`, id, kad, id, vrijemePunila)
			nuzno(t, err)
		}
	}
	_, err := PopraviNecitljivaVremena(ctxRaz, c.db, c.rec)
	nuzno(t, err)
	if n := brojRedaka(t, c.db, `SELECT count(*) FROM odbacena_ocitanja`); n != 2 {
		t.Errorf("ostalo je %d redaka, a ispravna su dva", n)
	}
}

// Popravljena dužnost ne vrijedi odmah, ni u istoj sekundi, ni kad knjiga
// nema njezinu verziju
func TestPopravljenaDuznostOdmahNeVrijedi(t *testing.T) {
	c := noviCvor(t, "ured")
	racun, duznost := racunIDuznost(t, c, nil)
	_, err := PopraviNecitljivaVremena(ctxRaz, c.db, c.rec)
	nuzno(t, err)
	d, err := NewUserRepository(c.db, c.rec).GetDutiesForUser(uuid.MustParse(racun))
	nuzno(t, err)
	if len(d) != 0 {
		t.Errorf("dužnost %s vrijedi odmah nakon popravka: %+v", duznost, d)
	}
}

// Dužnost s istekom koji tek u UTC-u izlazi iz godina primjenjuje se kao
// istekla, bez greške
func TestIstekNaRubuGodinaPrimjenjujeSe(t *testing.T) {
	m := novaMreza(t, laptopMreze)
	k, b := m.kljucem, m.ostala[0]
	_, d, v := losaDuznost(t, m, models.RoleNationalDeputy, false, "9999-12-31T23:30:00-05:00")
	izravnoUKnjigu(t, k.db, v)
	primijeniSve(t, k)
	nuzno(t, PotvrdiPromjenuPrava(ctxRaz, k.db, k.rec, m.potpis, v.VersionID, "ana"))
	for range 2 {
		posalji(t, k, b)
		obnovi(t, b)
	}
	if red := tekstRetka(t, b, EntityDuties, "id", d.ID.String()); red == nil || red["expires_at"] != istekPoOznaci(v.VersionID).String() {
		t.Errorf("dužnost na drugom računalu: %v", red)
	}
}

// Sadržaj koji se ne da zapisati javlja grešku, a ne praznu verziju
func TestSDrugimSadrzajemJavljaGresku(t *testing.T) {
	if _, _, err := sDrugimSadrzajem(ledger.Version{}, godina10000); err == nil {
		t.Error("greška slaganja sadržaja nije javljena")
	}
}

// „Prava i lozinka su isti” piše samo kad su kao u zadnjoj verziji u knjizi
func TestPopravljenRacunIstaPrava(t *testing.T) {
	c := noviCvor(t, "ured")
	racuni := NewUserRepository(c.db, c.rec)
	isti, drugi := noviAdmin("isti"), noviAdmin("drugi")
	nuzno(t, racuni.CreateUser(&isti, nil))
	nuzno(t, racuni.CreateUser(&drugi, nil))
	bezVerzija, _ := racunIDuznost(t, c, nil)
	for _, id := range []string{isti.ID.String(), drugi.ID.String()} {
		pokvariVremena(t, c, praviloZa(t, EntityUsers), id, godina10000, "created_at")
	}
	_, err := c.db.Exec(`UPDATE users SET is_active = 0 WHERE id = ?`, drugi.ID.String())
	nuzno(t, err)
	_, err = PopraviNecitljivaVremena(ctxRaz, c.db, c.rec)
	nuzno(t, err)
	popis, err := PopravljenaVremena(ctxRaz, c.db)
	nuzno(t, err)
	ima := map[string]bool{}
	for _, p := range popis {
		if p.Racun() {
			ima[p.Zapis] = p.PravaIsta
		}
	}
	if len(ima) != 3 || !ima[isti.ID.String()] || ima[drugi.ID.String()] || ima[bezVerzija] {
		t.Errorf("isti %v, drugi %v, bez verzije %v (%d)", ima[isti.ID.String()], ima[drugi.ID.String()], ima[bezVerzija], len(ima))
	}
}
