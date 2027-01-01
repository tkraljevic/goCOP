package repository

import (
	"bytes"
	"encoding/json"
	"log"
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

// Obnova zapisa nakon brisanja neispravnih verzija (apply_nakon_brisanja.go).
// Sat drugog računala išao je tri dana naprijed; osobe su izmišljene.

// izBuducnosti je verzija zapisa s oznakom tri dana ispred sata; n razlikuje
// verzije istog testa i slaže im redoslijed
func izBuducnosti(t *testing.T, entitet, id string, n int, sadrzaj any) ledger.Version {
	t.Helper()
	v := verzijaZa(t, entitet, id, oznakaU(time.Now().Add(72*time.Hour+time.Duration(n)*time.Minute), n), sadrzaj)
	v.NodeID, v.CreatedAt = drugoRacunalo, time.Now()
	return v
}

func kaoBrisanje(v ledger.Version) ledger.Version {
	v.Archived = true
	return v
}

// ocisti obriše neispravne i obnovi zapise; želi n obrisanih, bez greške i
// bez nove verzije u knjizi
func ocisti(t *testing.T, c *cvor, n int) ObnovaNakonBrisanja {
	t.Helper()
	prije := brojVerzijaUKnjizi(t, c)
	obrisane, err := c.rec.ObrisiNeispravne(ctxRaz, time.Now(), true)
	nuzno(t, err)
	if len(obrisane) != n {
		t.Fatalf("obrisano %d neispravnih, očekivano %d", len(obrisane), n)
	}
	o, err := ObnoviNakonBrisanja(ctxRaz, c.db, c.rec, obrisane)
	nuzno(t, err)
	if poslije := brojVerzijaUKnjizi(t, c); poslije != prije-n {
		t.Errorf("u knjizi je %d verzija, očekivano %d", poslije, prije-n)
	}
	return o
}

// zeliObnovu uspoređuje ishod s očekivanim
func zeliObnovu(t *testing.T, opis string, o, zeli ObnovaNakonBrisanja) {
	t.Helper()
	if o.Obnovljeno != zeli.Obnovljeno || o.Neuspjelo != zeli.Neuspjelo || o.NaPotvrdi != zeli.NaPotvrdi || o.Ostaci != zeli.Ostaci || !maps.Equal(o.BezVerzije, zeli.BezVerzije) {
		t.Errorf("%s: %+v, očekivano %+v", opis, o, zeli)
	}
}

func tekstIz(t *testing.T, c *cvor, upit string, args ...any) string {
	t.Helper()
	var s string
	nuzno(t, c.db.QueryRow(upit, args...).Scan(&s))
	return s
}

func probnoOcitanje(cm *int) models.Reading {
	return models.Reading{ID: uuid.New(), StationID: osnovaLetva.String(), MeasuredAt: time.Now().Add(-3 * time.Hour), LevelCm: cm}
}

func vodostajZapisa(t *testing.T, c *cvor, id uuid.UUID) string {
	t.Helper()
	return tekstIz(t, c, `SELECT COALESCE(CAST(level_cm AS TEXT), 'prazno') FROM readings WHERE id = ?`, id.String())
}

// Očitanje, upis dnevnika, list i dežurstvo s verzijom iz budućnosti nakon
// brisanja vrijede kao u zadnjoj ispravnoj verziji, i kad redak na površini
// već postoji. Drugo brisanje nema što mijenjati.
func TestObnovaNakonBrisanjaVracaIspravak(t *testing.T) {
	sNedovrsenima(t)
	c := noviCvor(t, "ured")
	d := ovjerenSDjecom(t, time.Now())
	nuzno(t, primiPaket(t, c, d.pocetak...))

	jedan, dva, krivo := 1, 2, 999
	o := probnoOcitanje(&jedan)
	stara := verzijaZa(t, EntityReadings, o.ID.String(), vid(1), o)
	o.LevelCm = &dva
	ispravak := verzijaZa(t, EntityReadings, o.ID.String(), vid(2), o)
	o.LevelCm = &krivo
	nuzno(t, primiPaket(t, c, stara, ispravak, izBuducnosti(t, EntityReadings, o.ID.String(), 1, o)))

	var upis models.JournalEntry
	nuzno(t, json.Unmarshal(d.pocetak[1].Payload, &upis))
	upis.Text = "krivo"
	var list models.JournalSheet
	nuzno(t, json.Unmarshal(d.pocetak[2].Payload, &list))
	list.Number = 99
	var dez models.Dezurstvo
	nuzno(t, json.Unmarshal(d.pocetak[3].Payload, &dez))
	dez.Napomena = "krivo"
	nuzno(t, primiPaket(t, c, izBuducnosti(t, EntityJournalEntries, d.upis, 2, upis),
		izBuducnosti(t, EntityJournalSheets, d.list, 3, list), izBuducnosti(t, EntityDezurstva, d.dezura, 4, dez)))
	stanje := func() [4]string {
		return [4]string{vodostajZapisa(t, c, o.ID), tekstIz(t, c, `SELECT text FROM journal_entries WHERE id = ?`, d.upis),
			tekstIz(t, c, `SELECT CAST(number AS TEXT) FROM journal_sheets WHERE id = ?`, d.list),
			tekstIz(t, c, `SELECT napomena FROM dezurstva WHERE id = ?`, d.dezura)}
	}
	if s := stanje(); s != [4]string{"999", "krivo", "99", "krivo"} {
		t.Fatalf("prije brisanja: %v", s)
	}
	zeliObnovu(t, "prvo brisanje", ocisti(t, c, 4), ObnovaNakonBrisanja{Obnovljeno: 4})
	for range 2 {
		if s := stanje(); s != [4]string{"2", "vodostaj 312", "1", ""} {
			t.Errorf("nakon brisanja: %v", s)
		}
		zeliObnovu(t, "ponovljeno brisanje", ocisti(t, c, 0), ObnovaNakonBrisanja{})
	}
}

// Dvije neispravne verzije istog zapisa jedan su zapis. Ispražnjeno očitanje
// vraća vrijednost, a ispravno ispražnjeno ostaje prazno. Obrisano se vrati,
// a ispravno obrisano opet nestane.
func TestObnovaNakonBrisanjaOcitanja(t *testing.T) {
	sNedovrsenima(t)
	cm := 120
	pun, prazan := &cm, (*int)(nil)
	for _, s := range []struct {
		opis              string
		ispravno, buduce  *int
		obrisano, brisano bool // zadnja ispravna, odnosno buduća verzija je brisanje
		zeli              string
	}{
		{"ispražnjeno iz budućnosti", pun, prazan, false, false, "120"},
		{"ispravno ispražnjeno", prazan, pun, false, false, "prazno"},
		{"obrisano iz budućnosti", pun, pun, false, true, "120"},
		{"ispravno obrisano", pun, pun, true, false, ""},
	} {
		c := noviCvor(t, "ured")
		o := probnoOcitanje(pun)
		id := o.ID.String()
		prva := verzijaZa(t, EntityReadings, id, vid(1), o)
		o.LevelCm = s.ispravno
		ispravna := verzijaZa(t, EntityReadings, id, vid(2), o)
		ispravna.Archived = s.obrisano
		o.LevelCm = s.buduce
		b1, b2 := izBuducnosti(t, EntityReadings, id, 1, o), izBuducnosti(t, EntityReadings, id, 2, o)
		b2.Archived = s.brisano
		nuzno(t, primiPaket(t, c, prva, ispravna, b1, b2))
		zeliObnovu(t, s.opis, ocisti(t, c, 2), ObnovaNakonBrisanja{Obnovljeno: 1})
		dobiveno := ""
		if redakaNaPovrsini(t, c, "readings") > 0 {
			dobiveno = vodostajZapisa(t, c, o.ID)
		}
		if dobiveno != s.zeli {
			t.Errorf("%s: na površini %q, očekivano %q", s.opis, dobiveno, s.zeli)
		}
	}
}

// Očitanje koje je na površini obnavlja se i kad je izvan razdoblja koje
// računalo drži, a ono kojeg nema ne dolazi
func TestObnovaNakonBrisanjaStarogOcitanja(t *testing.T) {
	sNedovrsenima(t)
	prije := readingPolicy.Load()
	t.Cleanup(func() { readingPolicy.Store(prije) })
	readingPolicy.Store(nil)
	c := noviCvor(t, "ured")
	cm, krivo := 120, 999
	var ids []uuid.UUID
	for i := range 2 {
		o := probnoOcitanje(&cm)
		o.MeasuredAt = time.Now().AddDate(-3, 0, -i)
		ispravna := verzijaZa(t, EntityReadings, o.ID.String(), vid(1+i), o)
		o.LevelCm = &krivo
		nuzno(t, primiPaket(t, c, ispravna, izBuducnosti(t, EntityReadings, o.ID.String(), 1+i, o)))
		ids = append(ids, o.ID)
	}
	_, err := c.db.Exec(`DELETE FROM readings WHERE id = ?`, ids[1].String())
	nuzno(t, err)
	SetReadingHistoryPolicy(ReadingHistoryPolicy{Months: 12})
	ocisti(t, c, 2)
	if s := vodostajZapisa(t, c, ids[0]); s != "120" {
		t.Errorf("staro očitanje je %s", s)
	}
	if n := redakaNaPovrsini(t, c, "readings"); n != 1 {
		t.Errorf("očitanja na površini: %d, očekivano 1", n)
	}
}

// Oznaka kvara koju je krivo računalo zatvorilo opet je otvorena, i obratno
func TestObnovaNakonBrisanjaOznakeKvara(t *testing.T) {
	sNedovrsenima(t)
	kraj := time.Now().Add(-time.Hour)
	for opis, s := range map[string]struct {
		ispravno, buduce *time.Time
		otvorenih        int
	}{"zatvorena iz budućnosti": {nil, &kraj, 1}, "otvorena iz budućnosti": {&kraj, nil, 0}} {
		c := noviCvor(t, "ured")
		k := models.KvarUredjaja{ID: uuid.NewString(), Letva: osnovaLetva.String(), Od: kraj.Add(-time.Hour), Do: s.ispravno, Razlog: "led", CreatedAt: kraj, UpdatedAt: kraj}
		ispravna := verzijaZa(t, EntityKvaroviUredjaja, k.ID, vid(1), k)
		k.Do = s.buduce
		nuzno(t, primiPaket(t, c, ispravna, izBuducnosti(t, EntityKvaroviUredjaja, k.ID, 1, k)))
		zeliObnovu(t, opis, ocisti(t, c, 1), ObnovaNakonBrisanja{Obnovljeno: 1})
		if n := brojRedaka(t, c.db, `SELECT COUNT(*) FROM kvarovi_uredjaja WHERE do_ IS NULL`); n != s.otvorenih {
			t.Errorf("%s: otvorenih oznaka %d, očekivano %d", opis, n, s.otvorenih)
		}
	}
}

// Zapis kojem u knjizi ne ostane verzija za površinu ostaje kakav je bio i
// broji se po vrsti; tako i onaj kojem je ostala samo verzija tuđe oznake
func TestObnovaNakonBrisanjaBezVerzije(t *testing.T) {
	sNedovrsenima(t)
	c := noviCvor(t, "ured")
	cm := 120
	o, p := probnoOcitanje(&cm), probnoOcitanje(&cm)
	p.MeasuredAt = p.MeasuredAt.Add(time.Hour)
	tudja := verzijaZa(t, EntityReadings, p.ID.String(), vid(1), o) // u sadržaju je oznaka drugog zapisa
	k := models.KvarUredjaja{ID: uuid.NewString(), Letva: osnovaLetva.String(), Od: time.Now(), Razlog: "led", CreatedAt: time.Now(), UpdatedAt: time.Now()}
	nuzno(t, primiPaket(t, c, tudja, izBuducnosti(t, EntityReadings, o.ID.String(), 1, o), izBuducnosti(t, EntityReadings, p.ID.String(), 2, p),
		izBuducnosti(t, EntityKvaroviUredjaja, k.ID, 3, k)))
	zeliObnovu(t, "bez verzije", ocisti(t, c, 3),
		ObnovaNakonBrisanja{BezVerzije: map[string]int{EntityReadings: 2, EntityKvaroviUredjaja: 1}})
	if a, b := redakaNaPovrsini(t, c, "readings"), redakaNaPovrsini(t, c, "kvarovi_uredjaja"); a != 2 || b != 1 {
		t.Errorf("na površini %d očitanja i %d oznaka kvara, očekivano 2 i 1", a, b)
	}
}

// Dnevnik obrisan verzijom iz budućnosti vraća se sa svime što je u njemu
func TestObnovaNakonBrisanjaDnevnikaSDjecom(t *testing.T) {
	sNedovrsenima(t)
	c := noviCvor(t, "ured")
	d := ovjerenSDjecom(t, time.Now())
	nuzno(t, primiPaket(t, c, d.pocetak...))
	nuzno(t, primiPaket(t, c, kaoBrisanje(izBuducnosti(t, EntityJournals, d.j.ID, 1, d.j))))
	if n := stanjeOvjerenog(t, c, d); len(n) < 3 {
		t.Fatalf("brisanje nije uzelo dnevnik: nedostaje samo %v", n)
	}
	zeliObnovu(t, "obrisan dnevnik", ocisti(t, c, 1), ObnovaNakonBrisanja{Obnovljeno: 1})
	// ovjere ni prije nije bilo, a sve ostalo mora biti tu
	if n := stanjeOvjerenog(t, c, d); len(n) != 1 || n[0] != "ovjera" {
		t.Errorf("nakon obnove nedostaje %v", n)
	}
}

// Ovjera iz budućnosti držala je obrisan dnevnik; bez nje on i sve u njemu
// opet je obrisano. Ovjera iz ispravne verzije ostaje.
func TestObnovaNakonBrisanjaOvjereDnevnika(t *testing.T) {
	sNedovrsenima(t)
	kad := time.Date(2026, 10, 30, 14, 0, 0, 0, time.UTC)
	d := ovjerenSDjecom(t, kad.Add(time.Hour))
	var ovjeren models.Journal
	nuzno(t, json.Unmarshal(d.ovjera[0].Payload, &ovjeren))

	c := noviCvor(t, "ured")
	nuzno(t, primiPaket(t, c, spoji(d.pocetak, d.brisanje, []ledger.Version{izBuducnosti(t, EntityJournals, d.j.ID, 1, ovjeren)})...))
	if n := stanjeOvjerenog(t, c, d); len(n) != 0 {
		t.Fatalf("ovjera ne drži dnevnik: nedostaje %v", n)
	}
	ocisti(t, c, 1)
	if n := stanjeOvjerenog(t, c, d); len(n) != 4 {
		t.Errorf("bez ovjere nedostaje samo %v", n)
	}

	c = noviCvor(t, "ured")
	nuzno(t, primiPaket(t, c, spoji(d.pocetak, d.ovjera, []ledger.Version{kaoBrisanje(izBuducnosti(t, EntityJournals, d.j.ID, 1, d.j))})...))
	ocisti(t, c, 1)
	if n := stanjeOvjerenog(t, c, d); len(n) != 0 {
		t.Errorf("ispravna ovjera: nedostaje %v", n)
	}
}

// Akt ovjeren verzijom iz budućnosti opet je nacrt, a ispravno ovjeren ostaje
// ovjeren i kad je poslije ovjere u knjizi noviji nacrt
func TestObnovaNakonBrisanjaAkta(t *testing.T) {
	sNedovrsenima(t)
	c := noviCvor(t, "ured")
	nacrt := models.Akt{ID: "akt-1", Sektor: "B", AreaID: 16, Godina: 2026, Radnja: models.AktUspostava, Stupanj: models.PhasePrep,
		Status: models.AktNacrt, Vrijedi: time.Date(2026, 10, 6, 3, 0, 0, 0, models.Zagreb)}
	drugi := nacrt
	drugi.ID = "akt-2"
	ovjeriAkt := func(a models.Akt, broj int, napomena string) models.Akt {
		a.Status, a.Broj, a.Potpis, a.Napomena = models.AktOvjeren, broj, "potpis", napomena
		return a
	}
	nuzno(t, primiPaket(t, c, verzijaZa(t, EntityAkti, "akt-1", vid(1), nacrt), izBuducnosti(t, EntityAkti, "akt-1", 1, ovjeriAkt(nacrt, 1, "krivo")),
		verzijaZa(t, EntityAkti, "akt-2", vid(2), ovjeriAkt(drugi, 2, "ispravno")), verzijaZa(t, EntityAkti, "akt-2", vid(3), drugi),
		izBuducnosti(t, EntityAkti, "akt-2", 2, ovjeriAkt(drugi, 2, "krivo"))))
	zeliObnovu(t, "akti", ocisti(t, c, 2), ObnovaNakonBrisanja{Obnovljeno: 2})
	repo := NewAktiRepository(c.db, c.rec)
	a, err := repo.GetAkt(ctxRaz, "akt-1")
	nuzno(t, err)
	b, err := repo.GetAkt(ctxRaz, "akt-2")
	nuzno(t, err)
	if a == nil || a.Ovjeren() || b == nil || !b.Ovjeren() || b.Napomena != "ispravno" {
		t.Errorf("akti nakon brisanja: %+v\n%+v", a, b)
	}
}

// Potpis dnevnog lista koji je nosila samo obrisana verzija ne ostavlja
// dvojnika, a dvojnik čiji je potpis u knjizi ostaje
func TestObnovaNakonBrisanjaDvojnikaLista(t *testing.T) {
	sNedovrsenima(t)
	a, b := noviCvor(t, "posluzitelj"), noviCvor(t, "laptop")
	prvi := predajIvu(t, a, "prvi")
	predajIvu(t, b, "drugi")
	posalji(t, b, a)
	treci := listIve("krivo")
	treci.ID = prvi.ID
	kad := time.Now().Add(73 * time.Hour)
	treci.PredanoAt, treci.CreatedAt, treci.UpdatedAt = &kad, time.Now(), time.Now()
	nuzno(t, primiPaket(t, a, izBuducnosti(t, EntityVodocuvarski, prvi.ID, 1, treci)))
	if n := len(listoviIve(t, a)); n != 3 {
		t.Fatalf("listova prije brisanja %d, očekivana 3", n)
	}
	zeliObnovu(t, "dnevni list", ocisti(t, a, 1), ObnovaNakonBrisanja{Obnovljeno: 1})
	posalji(t, a, b)
	for _, n := range []*cvor{a, b} {
		l := listoviIve(t, n)
		if len(l) != 2 || l[0].Opis == "krivo" || l[1].Opis == "krivo" {
			t.Errorf("%s: %d listova: %+v", n.ime, len(l), l)
		}
	}
}

// Promjena prava iz obrisane verzije više ne čeka potvrdu, pa se račun opet
// može mijenjati. Čeka ona koju je obrisana zamijenila, i tako se i broji.
func TestObnovaNakonBrisanjaPravaRacuna(t *testing.T) {
	c, u := uredSRacunom(t, false)
	podignut := u
	podignut.IsGlobalAdmin = true
	buduca := func(n int) ledger.Version {
		return izBuducnosti(t, EntityUsers, u.ID.String(), n, versionOfUser(podignut))
	}
	primi(t, c, []ledger.Version{buduca(1)})
	if len(cekaju(t, c)) != 1 {
		t.Fatal("promjena prava ne čeka")
	}
	zeliObnovu(t, "samo iz budućnosti", ocisti(t, c, 1), ObnovaNakonBrisanja{Obnovljeno: 1})
	if p := cekaju(t, c); len(p) != 0 {
		t.Errorf("čeka promjena koje više nema: %+v", p)
	}
	u.Phone = "099 1"
	nuzno(t, NewUserRepository(c.db, c.rec).UpdateUser(&u))

	podignut.Phone, podignut.UpdatedAt = "099 2", time.Now()
	ispravna := tudjiRacun(t, podignut)
	primi(t, c, []ledger.Version{ispravna})
	podignut.Phone = "099 3"
	primi(t, c, []ledger.Version{buduca(2)})
	zeliObnovu(t, "ispod je ispravna promjena prava", ocisti(t, c, 1), ObnovaNakonBrisanja{NaPotvrdi: 1})
	jedinaCeka(t, c, ispravna)
	if tel, zast := stupacRacuna(t, c, u.ID, "phone"), stupacRacuna(t, c, u.ID, "is_global_admin"); tel != "099 2" || zast != "0" {
		t.Errorf("telefon %q, zastavica %q", tel, zast)
	}
}

// Zapis koji ne prođe ne zaustavlja ostale, broji se i čeka sljedeću
// primjenu. Zapis koji je čekao i prije brisanja ne broji se.
func TestObnovaNakonBrisanjaDjelomicna(t *testing.T) {
	sNedovrsenima(t)
	c := noviCvor(t, "ured")
	cm, krivo := 120, 999
	o := probnoOcitanje(&cm)
	k := models.KvarUredjaja{ID: uuid.NewString(), Letva: osnovaLetva.String(), Od: time.Now(), Razlog: "led", CreatedAt: time.Now(), UpdatedAt: time.Now()}
	ispravne := []ledger.Version{verzijaZa(t, EntityReadings, o.ID.String(), vid(1), o), verzijaZa(t, EntityKvaroviUredjaja, k.ID, vid(2), k)}
	o.LevelCm, k.Razlog = &krivo, "krivo"
	nuzno(t, primiPaket(t, c, append(ispravne, izBuducnosti(t, EntityReadings, o.ID.String(), 1, o), izBuducnosti(t, EntityKvaroviUredjaja, k.ID, 2, k))...))
	sam := models.JournalSheet{ID: uuid.NewString(), JournalID: uuid.NewString(), Number: 1, Date: time.Now()} // dnevnik još nije stigao
	if primiPaket(t, c, verzijaZa(t, EntityJournalSheets, sam.ID, vid(3), sam)) == nil {
		t.Fatal("list bez dnevnika je prošao")
	}
	_, err := c.db.Exec(`CREATE TRIGGER kvar_zatvoren BEFORE UPDATE ON kvarovi_uredjaja BEGIN SELECT RAISE(ABORT, 'zabranjeno'); END`)
	nuzno(t, err)
	zeliObnovu(t, "jedan ne prolazi", ocisti(t, c, 2), ObnovaNakonBrisanja{Obnovljeno: 1, Neuspjelo: 1})
	if s := vodostajZapisa(t, c, o.ID); s != "120" {
		t.Errorf("očitanje nije obnovljeno: %s", s)
	}
	if !nedovrsen(EntityKvaroviUredjaja + "|" + k.ID) {
		t.Error("oznaka kvara ne čeka ponovni pokušaj")
	}
	_, err = c.db.Exec(`DROP TRIGGER kvar_zatvoren`)
	nuzno(t, err)
	_ = ApplyVersions(ctxRaz, c.db, c.rec, nil) // list bez dnevnika i dalje ne prolazi
	if s := tekstIz(t, c, `SELECT razlog FROM kvarovi_uredjaja WHERE id = ?`, k.ID); s != "led" {
		t.Errorf("ponovni pokušaj: razlog je %q", s)
	}
}

// Greška baze vraća se, a zapisi tada čekaju sljedeću primjenu
func TestObnovaNakonBrisanjaGreskeBaze(t *testing.T) {
	cm := 120
	o := probnoOcitanje(&cm)
	for opis, s := range map[string]struct {
		entitet string
		kvar    string
	}{
		"knjiga":         {EntityReadings, `DROP TABLE record_versions`},
		"potvrde prava":  {EntityUsers, `DROP TABLE prava_na_potvrdi`},
		"čitanje knjige": {EntityVodocuvarski, `ALTER TABLE record_versions RENAME COLUMN channel TO x`},
	} {
		t.Run(opis, func(t *testing.T) {
			sNedovrsenima(t)
			c := noviCvor(t, "ured")
			nuzno(t, primiPaket(t, c, verzijaZa(t, EntityReadings, o.ID.String(), vid(1), o)))
			list := predajIvu(t, c, "ispravan")
			kad := time.Now().Add(73 * time.Hour)
			list.PredanoAt = &kad
			obrisana := izBuducnosti(t, s.entitet, list.ID, 1, list)
			if s.entitet == EntityVodocuvarski { // drugi potpis ostavi dvojnika na površini
				nuzno(t, primiPaket(t, c, obrisana))
				_, err := c.rec.ObrisiNeispravne(ctxRaz, time.Now(), true)
				nuzno(t, err)
			}
			_, err := c.db.Exec(s.kvar)
			nuzno(t, err)
			if o, err := ObnoviNakonBrisanja(ctxRaz, c.db, c.rec, []ledger.Version{obrisana}); err == nil || o.Obnovljeno != 0 {
				t.Errorf("ishod %+v, greška %v", o, err)
			}
			if !nedovrsen(s.entitet + "|" + list.ID) {
				t.Error("zapis ne čeka ponovni pokušaj")
			}
		})
	}
}

// Zapis čije se verzije ne daju pročitati preskoči se kad im je godina
// nemoguća, a inače je greška
func TestZadnjeZaObnovuNecitljivo(t *testing.T) {
	c := noviCvor(t, "ured")
	upisi := func(id, nastala string) zapisKnjige {
		_, err := c.db.Exec(`INSERT INTO record_versions (version_id, entity, entity_id, node_id, payload, created_at)
			VALUES (?, ?, ?, 'laptop', '{}', ?)`, id, EntityJournalSheets, id, nastala)
		nuzno(t, err)
		return zapisKnjige{EntityJournalSheets, id}
	}
	nemoguca, krivo := upisi(vid(1), "10000-01-01T04:30:00Z"), upisi(vid(2), "jučer")
	if v, err := zadnjeZaObnovu(ctxRaz, c.rec, []zapisKnjige{nemoguca}); err != nil || len(v) != 0 {
		t.Errorf("nemoguća godina: %d verzija, %v", len(v), err)
	}
	if _, err := zadnjeZaObnovu(ctxRaz, c.rec, []zapisKnjige{krivo}); err == nil {
		t.Error("nečitljivo vrijeme mora javiti grešku")
	}
	nuzno(t, c.db.Close())
	if _, err := zadnjeZaObnovu(ctxRaz, c.rec, nil); err == nil {
		t.Error("zatvorena baza mora javiti grešku")
	}
	if _, _, err := zaObnovuSDjecom(ctxRaz, c.db, c.rec, []zapisKnjige{{EntityJournals, osnovaDnevnik}}); err == nil {
		t.Error("djeca iz zatvorene baze moraju javiti grešku")
	}
	if err := makniTragoveObrisanih(ctxRaz, c.db, nil); err == nil {
		t.Error("tragovi u zatvorenoj bazi moraju javiti grešku")
	}
	if _, err := naPotvrdi(ctxRaz, c.db, []zapisKnjige{{EntityUsers, "u"}}); err == nil {
		t.Error("potvrde iz zatvorene baze moraju javiti grešku")
	}
}

// Sažimanje prije brisanja ostavlja zadnju ispravnu verziju i kad je starija
// od roka, pa se zapis i tada ima na što vratiti
func TestObnovaNakonSazimanjaIBrisanja(t *testing.T) {
	sNedovrsenima(t)
	c := noviCvor(t, "ured")
	cm, krivo := 120, 999
	o := probnoOcitanje(&cm)
	ispravna := verzijaZa(t, EntityReadings, o.ID.String(), vid(1), o)
	o.LevelCm = &krivo
	nuzno(t, primiPaket(t, c, ispravna, izBuducnosti(t, EntityReadings, o.ID.String(), 1, o)))
	// granicu drže drugi zapisi istih računala
	p := probnoOcitanje(&cm)
	p.MeasuredAt = p.MeasuredAt.Add(time.Hour)
	nuzno(t, primiPaket(t, c, verzijaZa(t, EntityReadings, p.ID.String(), vid(2), p), izBuducnosti(t, EntityReadings, p.ID.String(), 2, p)))
	_, err := c.db.Exec(`UPDATE record_versions SET created_at = ?`, time.Now().AddDate(0, 0, -200).UTC())
	nuzno(t, err)
	_, err = SazmiKnjigu(ctxRaz, c.db, c.rec, time.Now().AddDate(0, 0, -90))
	nuzno(t, err)
	zeliObnovu(t, "nakon sažimanja", ocisti(t, c, 2), ObnovaNakonBrisanja{Obnovljeno: 2})
	if s := vodostajZapisa(t, c, o.ID); s != "120" {
		t.Errorf("očitanje je %s", s)
	}
}

// Računu i dužnosti kojima u knjizi ostane samo potpisana potvrda prava, a
// verzije više nema, brisanje ne oduzima ništa: ostaju na površini i nakon
// obnove i nakon ponovnog pokretanja, a administrator dobije koliko ih je.
func TestObnovaNakonBrisanjaPotvrdenogRacunaBezVerzije(t *testing.T) {
	m := novaMreza(t, laptopMreze)
	k, b := m.kljucem, m.ostala[0]
	u := noviAdmin("ppetric")
	d := upravaZa(u.ID)
	racun, duznost := izBuducnosti(t, EntityUsers, u.ID.String(), 1, versionOfUser(u)), izBuducnosti(t, EntityDuties, d.ID.String(), 2, d)
	primi(t, k, []ledger.Version{racun})
	odlukaRanijegPrograma(t, m, racun)
	primi(t, k, []ledger.Version{duznost})
	odlukaRanijegPrograma(t, m, duznost)
	posalji(t, k, b)
	for _, c := range []*cvor{k, b} {
		zeliObnovu(t, c.ime, ocisti(t, c, 2), ObnovaNakonBrisanja{BezVerzije: map[string]int{EntityUsers: 1, EntityDuties: 1}})
		for _, korak := range []string{"obnova", "pokretanje"} {
			if stupacRacuna(t, c, u.ID, "is_global_admin") != "1" || !duznostUPovrsini(t, c, d.ID) {
				t.Errorf("%s, %s: zastavica %q, dužnost %v", c.ime, korak, stupacRacuna(t, c, u.ID, "is_global_admin"), duznostUPovrsini(t, c, d.ID))
			}
			_, err := ReplaySurface(ctxRaz, c.db, c.rec)
			nuzno(t, err)
			_, err = ObnoviPovrsinu(ctxRaz, c.db, c.rec)
			nuzno(t, err)
		}
	}
}

// Isto i kad su iz budućnosti i račun ili dužnost i potvrda njihovih prava,
// npr. jer je računalu s ključem mreže sat bio naprijed: administrator dobije
// koliko je zapisa ostalo bez verzije, svaki jednom.
func TestObnovaNakonBrisanjaRacunaIPotvrde(t *testing.T) {
	m := novaMreza(t, laptopMreze)
	k, b := m.kljucem, m.ostala[0]
	u := noviAdmin("ppetric")
	nuzno(t, m.racuni(k).CreateUser(&u, nil))
	d := upravaZa(u.ID)
	nuzno(t, m.racuni(k).AddDuty(&d))
	uvjet := `entity_id IN (?, ?) OR (entity = '` + EntityPotvrdePrava + `' AND (entity_id LIKE ? OR entity_id LIKE ?))`
	args := []any{u.ID.String(), d.ID.String(), "%:" + u.ID.String() + ":%", "%:" + d.ID.String() + ":%"}
	n := brojRedaka(t, k.db, `SELECT count(*) FROM record_versions WHERE `+uvjet, args...)
	if n != 4 {
		t.Fatalf("verzija računa, dužnosti i potvrda ima %d", n)
	}
	pomakniU3Dana(t, k, uvjet, args...)
	zeliObnovu(t, "račun i dužnost", ocisti(t, k, n), ObnovaNakonBrisanja{BezVerzije: map[string]int{EntityUsers: 1, EntityDuties: 1}})
	if stupacRacuna(t, k, u.ID, "is_global_admin") != "1" || !duznostUPovrsini(t, k, d.ID) {
		t.Error("račun ili dužnost maknuti su s površine")
	}
	nuzno(t, m.racuni(k).UpdateUser(&u))
	posalji(t, k, b)
	if stupacRacuna(t, b, u.ID, "is_global_admin") != "1" {
		t.Error("ponovno spremljen račun nije stigao na drugo računalo")
	}
}

// pomakniU3Dana daje verzijama koje ispunjavaju uvjet oznake tri dana ispred
// sata, kao da ih je program napisao dok je sat bio kriv
func pomakniU3Dana(t *testing.T, c *cvor, uvjet string, args ...any) {
	t.Helper()
	ids, err := idsOf(ctxRaz, c.db, `SELECT version_id FROM record_versions WHERE `+uvjet+` ORDER BY version_id`, args...)
	nuzno(t, err)
	if len(ids) == 0 {
		t.Fatal("nema verzija za pomak")
	}
	for i, id := range ids {
		_, err := c.db.Exec(`UPDATE record_versions SET version_id = ? WHERE version_id = ?`,
			oznakaU(time.Now().Add(72*time.Hour+time.Duration(i)*time.Second), 900+i), id)
		nuzno(t, err)
	}
}

// Obrisana je samo potvrda prava, a verzija računa ili dužnosti je ostala:
// zapis bez potvrde opet čeka i tako se broji. Sama potvrda nije zapis koji
// bi netko trebao ponovno spremiti.
func TestObnovaNakonBrisanjaPotvrdePrava(t *testing.T) {
	m := novaMreza(t, laptopMreze)
	k, b := m.kljucem, m.ostala[0]
	u := noviAdmin("ppetric")
	nuzno(t, m.racuni(b).CreateUser(&u, nil))
	posalji(t, b, k)
	nuzno(t, PotvrdiPromjenuPrava(ctxRaz, k.db, k.rec, m.potpis, cekaju(t, k)[0].VersionID, tkoOdlucuje))
	pomakniU3Dana(t, k, `entity = ? AND entity_id LIKE 'users:%'`, EntityPotvrdePrava) // mreža i dalje traži potpisane odluke
	zeliObnovu(t, "račun bez potvrde", ocisti(t, k, 1), ObnovaNakonBrisanja{NaPotvrdi: 1})
	if n := len(cekaju(t, k)); n != 1 {
		t.Errorf("čeka %d promjena, očekivana 1", n)
	}
	// potvrda računa koje u knjizi nema ne traži ništa, ni ona koja se ne da pročitati
	bez := izBuducnosti(t, EntityPotvrdePrava, "p-1", 1, razmjena.PotvrdaPrava{ID: "p-1", Entitet: EntityUsers, Zapis: uuid.NewString()})
	necitljiva := bez
	necitljiva.VersionID, necitljiva.Payload = oznakaU(time.Now(), 7), json.RawMessage(`[]`)
	o, err := ObnoviNakonBrisanja(ctxRaz, k.db, k.rec, []ledger.Version{bez, necitljiva})
	nuzno(t, err)
	zeliObnovu(t, "potvrda bez računa", o, ObnovaNakonBrisanja{})
}

// Zapis kojem je zadnja obrisana verzija bila brisanje na površini ni ne
// stoji, a veza dionice i letve u knjizi ima samo spomenike: ni jedno ni drugo
// administrator nema što provjeriti. Opoziv ostaje na površini i nakon
// brisanja, pa se broji.
func TestObnovaNakonBrisanjaSamoSpomenika(t *testing.T) {
	sNedovrsenima(t)
	i := noviIzvorObrisaneLetve(t)
	i.obrisi(t)
	pomakniU3Dana(t, i.c, `archived = 1`)
	obrisane, err := i.c.rec.ObrisiNeispravne(ctxRaz, time.Now(), true)
	nuzno(t, err)
	if !slices.ContainsFunc(obrisane, func(v ledger.Version) bool { return v.Entity == EntitySectionStations }) {
		t.Fatal("među obrisanima nema veze dionice i letve")
	}
	o, err := ObnoviNakonBrisanja(ctxRaz, i.c.db, i.c.rec, obrisane)
	nuzno(t, err)
	if len(o.BezVerzije) != 0 || o.Obnovljeno == 0 {
		t.Errorf("letva vraćena s dionicom: %+v", o)
	}

	c := noviCvor(t, "ured")
	letve := NewStationRepository(c.db, c.rec)
	veza := kaoBrisanje(izBuducnosti(t, EntitySectionStations, "veza-1", 5, map[string]string{"id": "veza-1"}))
	ranija := veza
	ranija.VersionID, ranija.CreatedAt = vid(1), time.Now().UTC()
	nuzno(t, primiPaket(t, c, ranija, veza))
	zeliObnovu(t, "veza s ranijim spomenikom", ocisti(t, c, 1), ObnovaNakonBrisanja{})
	st := models.Station{Code: "PRB-1", Name: "Proba"}
	nuzno(t, letve.CreateStation(ctxRaz, &st))
	nuzno(t, letve.DeleteStation(ctxRaz, st.ID))
	pomakniU3Dana(t, c, `entity = ?`, EntityStations)
	zeliObnovu(t, "nastala i obrisana", ocisti(t, c, 2), ObnovaNakonBrisanja{})

	opoziv := opozivProbe("stari", "izmisljen-kljuc")
	nuzno(t, primiPaket(t, c, izBuducnosti(t, entitetOpozivi, opoziv.ID, 1, opoziv), kaoBrisanje(izBuducnosti(t, entitetOpozivi, opoziv.ID, 2, opoziv))))
	zeliObnovu(t, "opoziv", ocisti(t, c, 2), ObnovaNakonBrisanja{BezVerzije: map[string]int{entitetOpozivi: 1}})
}

// Predan dnevni list ostaje na površini i kad je zadnja obrisana verzija bila
// brisanje nacrta istog dana s drugog računala, pa se broji. Nacrt koji je
// napravljen i obrisan ne broji se.
func TestObnovaNakonBrisanjaPredanogListaINacrta(t *testing.T) {
	sNedovrsenima(t)
	a, b, c, d := noviCvor(t, "laptop"), noviCvor(t, "posluzitelj"), noviCvor(t, "ured"), noviCvor(t, "drugi-ured")
	predajIvu(t, a, "obilazak")
	time.Sleep(2 * time.Millisecond) // nacrt je noviji od predanog lista
	nacrti := NewVodocuvarRepository(b.db, b.rec)
	nuzno(t, nacrti.Save(ctxRaz, listIve("nacrt")))
	nuzno(t, nacrti.Delete(ctxRaz, models.IDListaVodocuvara(ivoIvic, danIve)))
	posalji(t, a, c)
	posalji(t, b, c)
	posalji(t, b, d)
	for _, n := range []*cvor{c, d} {
		pomakniU3Dana(t, n, `entity = ?`, EntityVodocuvarski)
	}

	zeliObnovu(t, "predan list", ocisti(t, c, 3), ObnovaNakonBrisanja{BezVerzije: map[string]int{EntityVodocuvarski: 1}})
	if l := jedanListIve(t, c); l.PredanoAt == nil || l.Opis != "obilazak" {
		t.Errorf("list nakon brisanja: %+v", l)
	}
	zeliObnovu(t, "samo nacrt", ocisti(t, d, 2), ObnovaNakonBrisanja{})
}

// Zapis svakog entiteta nađe se na površini po svom ključu, a zapisa kojeg
// ondje nema i entiteta koji površina ne zna nema
func TestZapisObrisaneVerzijeNaPovrsini(t *testing.T) {
	zaSlucajeveRazmjene(t)
	for _, s := range slucajeviRazmjene() {
		if s.tablica != s.entitet || s.kljuc != kljucZapisa(s.entitet) {
			t.Errorf("%s: tablica %s, ključ %s", s.entitet, s.tablica, s.kljuc)
		}
		ostao, err := ostaoNaPovrsini(ctxRaz, noviCvor(t, "ured").db, ledger.Version{Entity: s.entitet, EntityID: "nema", Archived: true})
		if err != nil || ostao {
			t.Errorf("%s: zapis kojeg nema stoji %v (%v)", s.entitet, ostao, err)
		}
	}
	c := noviCvor(t, "ured")
	if ostao, err := ostaoNaPovrsini(ctxRaz, c.db, ledger.Version{Entity: "nepoznato", EntityID: "1", Archived: true}); err != nil || ostao {
		t.Errorf("nepoznat entitet: %v (%v)", ostao, err)
	}
	nuzno(t, c.db.Close())
	o := ObnovaNakonBrisanja{BezVerzije: map[string]int{}}
	if err := o.bezVerzije(ctxRaz, c.db, []ledger.Version{{Entity: EntityStations, EntityID: "1", Archived: true}}); err == nil {
		t.Error("zatvorena baza mora javiti grešku")
	}
}

// Ispravak ili bilješka arhive samo iz budućnosti ustupa trenutak onome koji
// je u knjizi na njemu živ. Bez drugoga ostaje i broji se; onaj kojeg na
// površini nema samo se broji.
func TestObnovaNakonBrisanjaNaTrenutkuArhive(t *testing.T) {
	sNedovrsenima(t)
	trenutak := time.Date(2026, 3, 1, 6, 0, 0, 0, time.UTC)
	for _, s := range []struct {
		entitet, upit string
		zapis         func(tekst string, kad time.Time) (string, any)
	}{
		{EntityIspravci, `SELECT razlog FROM arhiva_ispravci`, func(tekst string, kad time.Time) (string, any) {
			i := models.ArhivaIspravak{ID: uuid.New(), Letva: "proba-letva", Velicina: "vodostaj", Korak: "satni", Vrijeme: trenutak, Razlog: tekst, CreatedAt: kad, UpdatedAt: kad}
			return i.ID.String(), i
		}},
		{EntityBiljeske, `SELECT tekst FROM arhiva_biljeske`, func(tekst string, kad time.Time) (string, any) {
			b := models.ArhivaBiljeska{ID: uuid.New(), Letva: "proba-letva", Velicina: "vodostaj", Korak: "satni", Vrijeme: trenutak, Vrsta: "napomena", Tekst: tekst, CreatedAt: kad, UpdatedAt: kad}
			return b.ID.String(), b
		}},
	} {
		c := noviCvor(t, "ured")
		id, dobar := s.zapis("ispravno", time.Now().Add(-time.Hour))
		idLosega, los := s.zapis("krivo", time.Now().Add(72*time.Hour))
		nuzno(t, primiPaket(t, c, verzijaZa(t, s.entitet, id, vid(1), dobar)))
		nuzno(t, primiPaket(t, c, izBuducnosti(t, s.entitet, idLosega, 1, los)))
		if x := tekstIz(t, c, s.upit); x != "krivo" {
			t.Fatalf("%s prije brisanja: %q", s.entitet, x)
		}
		zeliObnovu(t, s.entitet, ocisti(t, c, 1), ObnovaNakonBrisanja{Obnovljeno: 1})
		if x := tekstIz(t, c, s.upit); x != "ispravno" || redakaNaPovrsini(t, c, s.entitet) != 1 {
			t.Errorf("%s nakon brisanja: %q", s.entitet, x)
		}

		sam := noviCvor(t, "sam")
		nuzno(t, primiPaket(t, sam, izBuducnosti(t, s.entitet, idLosega, 1, los)))
		zeliObnovu(t, s.entitet+" bez drugoga", ocisti(t, sam, 1), ObnovaNakonBrisanja{BezVerzije: map[string]int{s.entitet: 1}})
		if n := redakaNaPovrsini(t, sam, s.entitet); n != 1 {
			t.Errorf("%s bez drugoga: %d redaka", s.entitet, n)
		}
		_, err := sam.db.Exec(`DELETE FROM ` + s.entitet)
		nuzno(t, err)
		o, err := ObnoviNakonBrisanja(ctxRaz, sam.db, sam.rec, []ledger.Version{izBuducnosti(t, s.entitet, idLosega, 1, los)})
		nuzno(t, err)
		zeliObnovu(t, s.entitet+" nije na površini", o, ObnovaNakonBrisanja{BezVerzije: map[string]int{s.entitet: 1}})
	}
}

// Greška baze pri ustupanju trenutka vraća se, a zapis čeka ponovni pokušaj
func TestTrenutakArhiveGreskeBaze(t *testing.T) {
	kad := time.Now()
	zapis := func(d time.Duration) models.ArhivaIspravak {
		return models.ArhivaIspravak{ID: uuid.New(), Letva: "proba-letva", Velicina: "vodostaj", Korak: "satni", Vrijeme: time.Date(2026, 3, 1, 6, 0, 0, 0, time.UTC), Razlog: "proba", CreatedAt: kad, UpdatedAt: kad.Add(d)}
	}
	for opis, kvar := range map[string]string{
		"nema površine": `DROP TABLE arhiva_ispravci`,
		"nema knjige":   `DROP TABLE record_versions`,
		"ne briše se":   `CREATE TRIGGER zatvoreno BEFORE DELETE ON arhiva_ispravci BEGIN SELECT RAISE(ABORT, 'zabranjeno'); END`,
	} {
		sNedovrsenima(t)
		c := noviCvor(t, "ured")
		dobar, los := zapis(0), zapis(time.Hour)
		nuzno(t, primiPaket(t, c, verzijaZa(t, EntityIspravci, dobar.ID.String(), vid(1), dobar), izBuducnosti(t, EntityIspravci, los.ID.String(), 1, los)))
		obrisane, err := c.rec.ObrisiNeispravne(ctxRaz, time.Now(), true)
		nuzno(t, err)
		_, err = c.db.Exec(kvar)
		nuzno(t, err)
		if vracen, err := vratiDrugiNaTrenutak(ctxRaz, c.db, obrisane[0]); err == nil || vracen {
			t.Errorf("%s: vraćen %v, greška %v", opis, vracen, err)
		}
		o := ObnovaNakonBrisanja{BezVerzije: map[string]int{}}
		if err := o.bezVerzije(ctxRaz, c.db, obrisane); err == nil {
			t.Errorf("%s: greška nije javljena", opis)
		}
		nuzno(t, c.db.Close())
		if _, err := vratiDrugiNaTrenutak(ctxRaz, c.db, obrisane[0]); err == nil {
			t.Errorf("%s: zatvorena baza mora javiti grešku", opis)
		}
	}
}

// Program je stao između brisanja i obnove, pa se popis obrisanih izgubio.
// Obnova iz knjige i tada makne dvojnika lista čijeg potpisa u knjizi nema i
// promjenu prava čije verzije nema, a dvojnik s potpisom u knjizi ostaje.
func TestObnovaIzKnjigeMiceOstatkeObrisanih(t *testing.T) {
	c, u := uredSRacunom(t, false)
	podignut := u
	podignut.IsGlobalAdmin, podignut.Phone = true, "099 2"
	ispravna := tudjiRacun(t, podignut)
	primi(t, c, []ledger.Version{ispravna})
	podignut.Phone = "099 3"
	primi(t, c, []ledger.Version{izBuducnosti(t, EntityUsers, u.ID.String(), 1, versionOfUser(podignut))})

	b := noviCvor(t, "laptop")
	prvi := predajIvu(t, c, "prvi")
	predajIvu(t, b, "drugi")
	posalji(t, b, c)
	treci := listIve("krivo")
	treci.ID = prvi.ID
	kad := time.Now().Add(73 * time.Hour)
	treci.PredanoAt, treci.CreatedAt, treci.UpdatedAt = &kad, time.Now(), time.Now()
	nuzno(t, primiPaket(t, c, izBuducnosti(t, EntityVodocuvarski, prvi.ID, 2, treci)))
	if n := len(listoviIve(t, c)); n != 3 {
		t.Fatalf("listova prije brisanja %d, očekivana 3", n)
	}
	_, err := c.rec.ObrisiNeispravne(ctxRaz, time.Now(), true)
	nuzno(t, err)

	for range 2 {
		_, err = ReplaySurface(ctxRaz, c.db, c.rec)
		nuzno(t, err)
		jedinaCeka(t, c, ispravna)
		l := listoviIve(t, c)
		if len(l) != 2 || l[0].Opis == "krivo" || l[1].Opis == "krivo" {
			t.Errorf("nakon obnove %d listova: %+v", len(l), l)
		}
	}
	// dvojnik s potpisom u knjizi ne ovisi o primjeni koja slijedi, a list bez
	// ijedne verzije ostaje kakav jest
	nuzno(t, makniOstatke(ctxRaz, c.db))
	if n := len(listoviIve(t, c)); n != 2 {
		t.Errorf("s potpisima u knjizi ostalo je %d listova", n)
	}
	_, err = c.db.Exec(`DELETE FROM record_versions WHERE entity = ?`, EntityVodocuvarski)
	nuzno(t, err)
	nuzno(t, makniOstatke(ctxRaz, c.db))
	if n := len(listoviIve(t, c)); n != 2 {
		t.Errorf("bez verzija ostalo je %d listova", n)
	}
	nuzno(t, c.db.Close())
	if err := makniOstatke(ctxRaz, c.db); err == nil {
		t.Error("ostaci u zatvorenoj bazi moraju javiti grešku")
	}
	if _, err := ReplaySurface(ctxRaz, c.db, c.rec); err == nil {
		t.Error("obnova iz zatvorene baze mora javiti grešku")
	}
}

// Greška baze pri micanju ostataka vraća se
func TestOstaciObrisanihGreskeBaze(t *testing.T) {
	for opis, kvar := range map[string]string{
		"potvrde":  `DROP TABLE prava_na_potvrdi`,
		"listovi":  `DROP TABLE vodocuvarski_listovi`,
		"izvornik": `DROP TABLE vodocuvarski_izvornici`,
		"verzije":  `ALTER TABLE record_versions RENAME COLUMN channel TO x`,
	} {
		sNedovrsenima(t)
		c := noviCvor(t, "ured")
		l := predajIvu(t, c, "prvi")
		drugi := listIve("krivo")
		drugi.ID = l.ID
		kad := time.Now().Add(73 * time.Hour)
		drugi.PredanoAt, drugi.CreatedAt, drugi.UpdatedAt = &kad, time.Now(), time.Now()
		nuzno(t, primiPaket(t, c, izBuducnosti(t, EntityVodocuvarski, l.ID, 1, drugi)))
		_, err := c.rec.ObrisiNeispravne(ctxRaz, time.Now(), true)
		nuzno(t, err)
		_, err = c.db.Exec(kvar)
		nuzno(t, err)
		if err := makniOstatke(ctxRaz, c.db); err == nil {
			t.Errorf("%s: greška nije javljena", opis)
		}
	}
}

// List kojem se jedna verzija ne da pročitati ne zaustavlja obnovu ostalih,
// ni pri pokretanju ni nakon brisanja neispravnih zapisa; ostaje kakav jest i
// piše u dnevniku. Isto je i kad se ostaci ne daju maknuti.
func TestObnovaUzNecitljivList(t *testing.T) {
	const necitljiva = "nečitljiva verzija"
	for opis, kvar := range map[string]string{
		necitljiva: `UPDATE record_versions SET payload = '{' WHERE version_id = (SELECT MIN(version_id) FROM record_versions WHERE entity = '` + EntityVodocuvarski + `')`,
		"ostaci":   `CREATE TRIGGER zatvoreno BEFORE DELETE ON prava_na_potvrdi BEGIN SELECT RAISE(ABORT, 'zabranjeno'); END`,
	} {
		t.Run(opis, func(t *testing.T) {
			sNedovrsenima(t)
			c, b := noviCvor(t, "ured"), noviCvor(t, "laptop")
			predajIvu(t, c, "prvi")
			predajIvu(t, b, "drugi")
			posalji(t, b, c)
			prije := len(listoviIve(t, c))
			if prije != 2 {
				t.Fatalf("listova %d, a trebaju dva potpisa", prije)
			}
			dobro, krivo := 1, 999
			o := probnoOcitanje(&dobro)
			nuzno(t, primiPaket(t, c, verzijaZa(t, EntityReadings, o.ID.String(), vid(1), o)))
			o.LevelCm = &krivo
			nuzno(t, primiPaket(t, c, izBuducnosti(t, EntityReadings, o.ID.String(), 1, o)))
			letva := models.Station{Code: "PRB-9", Name: "Proba"}
			nuzno(t, NewStationRepository(c.db, c.rec).CreateStation(ctxRaz, &letva))
			// promjena koja čeka, a verzije nema, ostatak je koji treba maknuti
			_, err := c.db.Exec(`INSERT INTO prava_na_potvrdi (version_id, entity, entity_id, node_id, racun, promjene, otisak, stanje, stiglo)
				VALUES ('nema', 'users', 'nema', 'x', 'x', 'x', '', ?, '2026-01-01')`, PravaCeka)
			nuzno(t, err)
			_, err = c.db.Exec(kvar)
			nuzno(t, err)
			var dnevnik bytes.Buffer
			izlaz := log.Writer()
			log.SetOutput(&dnevnik)
			t.Cleanup(func() { log.SetOutput(izlaz) })

			obrisane, err := c.rec.ObrisiNeispravne(ctxRaz, time.Now(), true)
			nuzno(t, err)
			ishod, err := ObnoviNakonBrisanja(ctxRaz, c.db, c.rec, obrisane)
			if s := vodostajZapisa(t, c, o.ID); err != nil || ishod.Obnovljeno != 1 || s != "1" || ishod.Ostaci == (opis == necitljiva) {
				t.Errorf("nakon brisanja %+v (%v), očitanje %s", ishod, err, s)
			}
			if !strings.Contains(dnevnik.String(), "dnevnog lista nije provjeren") && !strings.Contains(dnevnik.String(), "zabranjeno") {
				t.Errorf("dnevnik: %s", dnevnik.String())
			}

			_, err = c.db.Exec(`UPDATE stations SET name = 'zastarjelo' WHERE id = ?`, letva.ID)
			nuzno(t, err)
			n, err := ReplaySurface(ctxRaz, c.db, c.rec)
			if ime := tekstIz(t, c, `SELECT name FROM stations WHERE id = ?`, letva.ID); ime != "Proba" || n == 0 {
				t.Errorf("pri pokretanju obnovljeno %d, letva %q", n, ime)
			}
			if err == nil {
				t.Error("obnova nije javila zapis koji nije prošao")
			}
			if n := len(listoviIve(t, c)); n != prije {
				t.Errorf("listova %d, a bilo ih je %d", n, prije)
			}
		})
	}
}

// Račun i dužnost kojima se u preostaloj verziji ne da pročitati neko vrijeme
// u sadržaju vraćaju se na nju kao svaki drugi zapis, i tako se i broje. O
// njima odlučuje i takva verzija (ideNaPovrsinu).
func TestObnovaNakonBrisanjaRacunaNecitljivaVremena(t *testing.T) {
	c := noviCvor(t, "ured")
	u := noviRacun("ana.anic")
	u.IsActive = false
	sektor := "B"
	d := models.Duty{ID: uuid.New(), UserID: u.ID, Role: models.RoleOperator, ScopeType: models.ScopeSector, SectorID: &sektor, IsActive: true, CreatedAt: time.Now()}
	stariRacun := neispravnogSadrzaja(t, verzijaZa(t, EntityUsers, u.ID.String(), vid(1), u))
	staraDuznost := neispravnogSadrzaja(t, verzijaZa(t, EntityDuties, d.ID.String(), vid(2), d))
	nuzno(t, primiPaket(t, c, stariRacun, staraDuznost))
	u.IsActive, d.IsPrimary = true, true
	nuzno(t, primiPaket(t, c, izBuducnosti(t, EntityUsers, u.ID.String(), 1, u), izBuducnosti(t, EntityDuties, d.ID.String(), 2, d)))
	aktivni := func() string {
		return stupacRacuna(t, c, u.ID, "is_active") + tekstIz(t, c, `SELECT CAST(is_primary AS TEXT) FROM duties WHERE id = ?`, d.ID.String())
	}
	if a := aktivni(); a != "11" {
		t.Fatalf("prije brisanja: %s", a)
	}
	zeliObnovu(t, "račun i dužnost", ocisti(t, c, 2), ObnovaNakonBrisanja{Obnovljeno: 2})
	if a := aktivni(); a != "00" {
		t.Errorf("nakon brisanja: %s", a)
	}
}
