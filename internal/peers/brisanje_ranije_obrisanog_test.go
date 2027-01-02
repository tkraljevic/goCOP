package peers

// Brisanje kanala kad tuđe brisanje nije zadnja verzija zapisa i kad je
// drugo računalo obrisalo roditelja zapisa napisanog ovdje.

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"gocop/internal/ledger"
	"gocop/internal/sadrzaj"
)

// uKanaluU su podaci koje koraci pripreme knjige dobivaju za kanal
func uKanaluU(s *Service, kanal string, obrisi bool) brisanjeKanalaU {
	oblik, najvisa := ledger.OznakeGranice(ledger.Sada())
	return brisanjeKanalaU{kanal: kanal, najvisa: najvisa, obrisi: obrisi, uGranicama: []any{
		sql.Named("kanal", kanal), sql.Named("cvor", s.rec.Cvor()), sql.Named("oblik", oblik), sql.Named("najvisa", najvisa),
	}}
}

// uTx je transakcija koja se na kraju testa poništi
func uTx(t *testing.T, s *Service) *sql.Tx {
	t.Helper()
	tx, err := s.db.BeginTx(ctxRub, nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = tx.Rollback() })
	return tx
}

// verzija upisuje verziju zapisa s tekstom i vraća njezinu oznaku
func verzija(t *testing.T, s *Service, rec *ledger.Recorder, kanal, entitet, id, tekst string, obrisano bool) string {
	t.Helper()
	pisi := rec.RecordIn
	if obrisano {
		pisi = rec.ArchiveIn
	}
	oznaka, err := pisi(ctxRub, s.db, kanal, entitet, id, map[string]string{"id": id, "tekst": tekst})
	if err != nil {
		t.Fatal(err)
	}
	return oznaka
}

// verzijeZapisa su sve verzije entiteta, i brisanja, redom oznaka
func verzijeZapisa(t *testing.T, s *Service, entitet string) []ledger.Version {
	t.Helper()
	sve, err := s.rec.Since(ctxRub, "", 0)
	if err != nil {
		t.Fatal(err)
	}
	return slices.DeleteFunc(sve, func(v ledger.Version) bool { return v.Entity != entitet })
}

// povijestZapisa je povijest zapisa u knjizi redom nastanka: „tekst” ili
// „-tekst” za brisanje
func povijestZapisa(t *testing.T, s *Service, entitet, id string) string {
	t.Helper()
	var out []string
	for _, v := range verzijeZapisa(t, s, entitet) {
		if v.EntityID != id {
			continue
		}
		var z struct{ Tekst string }
		if err := json.Unmarshal(v.Payload, &z); err != nil {
			t.Fatal(err)
		}
		if v.Archived {
			z.Tekst = "-" + z.Tekst
		}
		out = append(out, v.VersionID+" "+z.Tekst)
	}
	slices.Sort(out)
	for i, x := range out {
		_, out[i], _ = strings.Cut(x, " ")
	}
	return strings.Join(out, " ")
}

// Ured obriše zapis napisan ovdje, a zatim ga pod istom oznakom netko
// ponovno napiše. Nakon brisanja kanala zapis koji je ponovno napisao ured
// ostaje obrisan, a zapis koji je ponovno napisan ovdje ostaje živ. Prijašnji
// tekst vlastitim spomenikom pokriva samo zapis koji se slaže iz cijele
// povijesti. Pregled i brisanje moraju dati isto.
func TestBrisanjeKanalaTudjeBrisanjePaNovaVerzija(t *testing.T) {
	kanal := "vodocuvarski/16/2026"
	for _, c := range []struct {
		opis, entitet string
		upisi         []string // „o:” odavde, „u:” iz ureda, minus je brisanje
		ostaje        string
		vracaSe       int
	}{
		{"ured pa ured", "zapisi", []string{"o:prvi", "u:-prvi", "u:drugi"}, "prvi -prvi", 0},
		{"ured dvaput", "zapisi", []string{"o:prvi", "u:-prvi", "u:drugi", "u:-drugi", "u:treci"}, "prvi -prvi", 0},
		{"ured briše zadnji", "zapisi", []string{"o:prvi", "u:-prvi", "u:drugi", "u:-drugi"}, "prvi -prvi", 0},
		{"ured pa ovdje", "zapisi", []string{"o:prvi", "u:-prvi", "o:drugi"}, "prvi drugi", 0},
		{"ured pa ovdje, iz povijesti", "slozeni", []string{"o:prvi", "u:-prvi", "o:drugi"}, "prvi -prvi drugi", 0},
		{"ured pa ovdje pa ured, iz povijesti", "slozeni", []string{"o:prvi", "u:-prvi", "o:drugi", "u:-drugi", "u:treci"}, "prvi -prvi drugi -drugi", 0},
		{"obrisano i ovdje", "zapisi", []string{"o:prvi", "o:-prvi", "u:-prvi", "u:drugi"}, "prvi -prvi", 0},
		{"brisanje ne obuhvaća naše", "drukciji", []string{"o:prvi", "u:-nesto", "u:drugi"}, "prvi", 1},
		{"drugo brisanje obuhvaća naše", "drukciji", []string{"o:prvi", "u:-nesto", "u:drugi", "u:-prvi", "u:treci"}, "prvi -prvi", 0},
		{"brisanje ne obuhvaća naše, iz povijesti", "slozeni", []string{"o:prvi", "u:-nesto", "o:drugi"}, "prvi drugi", 0},
		{"samo ured", "zapisi", []string{"u:prvi", "u:-prvi", "u:drugi"}, "", 0},
	} {
		t.Run(c.opis, func(t *testing.T) {
			s := rubniCvor(t, "laptop-baranja")
			if err := s.PrijaviBrisanje(PrijavaBrisanja{
				Za:           func(string) (KoraciKanala, bool) { return KoraciKanala{}, true },
				UvijekObnovi: []string{"slozeni"},
				Spomenici:    map[string]SpomenikZapisa{"zapisi": NasSadrzaj},
			}); err != nil {
				t.Fatal(err)
			}
			rec := map[string]*ledger.Recorder{"o": s.rec, "u": ledger.New(s.db, "cop-osijek-ured")}
			for _, u := range c.upisi {
				tko, tekst, _ := strings.Cut(u, ":")
				verzija(t, s, rec[tko], kanal, c.entitet, "z-1", strings.TrimPrefix(tekst, "-"), strings.HasPrefix(tekst, "-"))
				time.Sleep(3 * time.Millisecond)
			}
			b := obrisiKanal(t, s, kanal)
			if got := povijestZapisa(t, s, c.entitet, "z-1"); got != c.ostaje {
				t.Errorf("u knjizi je ostalo %q, treba %q", got, c.ostaje)
			}
			if n := len(strings.Fields(c.ostaje)); b.OstajeVerzija != n || b.VracaSeZapisa != c.vracaSe {
				t.Errorf("brisanje: %+v, treba ostati %d verzija i vratiti se %d", b, n, c.vracaSe)
			}
			if drugo := obrisiKanal(t, s, kanal); drugo.Verzija != 0 || drugo.OstajeVerzija != b.OstajeVerzija {
				t.Errorf("drugo brisanje: %+v", drugo)
			}
		})
	}
}

// Sve verzije nastale su u istoj milisekundi, a zadnja je iz ureda. Vlastiti
// spomenik ipak ne prestigne nijednu: kad se kanal ponovno zaprati, uredova
// verzija opet je zadnja.
func TestVlastitiSpomenikNePrestigneNovijuVerziju(t *testing.T) {
	s := rubniCvor(t, "laptop-baranja")
	probnoBrisanje(t, s)
	kanal, ured := "prijave/16/2026", ledger.New(s.db, "cop-osijek-ured")
	verzija(t, s, s.rec, kanal, "prijave", "p-1", "prvi", false)
	brisanje := verzija(t, s, ured, kanal, "prijave", "p-1", "prvi", true)
	novija := verzija(t, s, ured, kanal, "prijave", "p-1", "drugi", false)
	tudje := verzijeZapisa(t, s, "prijave")
	obrisiKanal(t, s, kanal)
	if _, err := s.rec.Apply(ctxRub, tudje); err != nil {
		t.Fatal(err)
	}
	if got := povijestZapisa(t, s, "prijave", "p-1"); got != "prvi -prvi -prvi drugi" {
		t.Errorf("povijest nakon ponovnog praćenja: %q", got)
	}
	if v, err := s.rec.Latest(ctxRub, "prijave", "p-1"); err != nil || v.VersionID != novija {
		t.Errorf("zadnja verzija %+v, %v", v, err)
	}
	for _, v := range verzijeZapisa(t, s, "prijave") {
		if v.Archived && v.NodeID == s.rec.Cvor() && v.VersionID >= brisanje {
			t.Errorf("vlastiti spomenik %s stoji iza uredova brisanja %s", v.VersionID, brisanje)
		}
	}
}

// Drugo računalo obrisalo je roditelja, a dijete je napisano ovdje. Brisanje
// kanala čuva spomenik roditelja samo dok ovdje ostaje živo dijete, a o
// roditelju u knjizi ne ostaje ništa. Spomenik nosi samo oznaku, a ne tuđi
// sadržaj.
func TestTudjiSpomeniciRoditeljaRuboviIGreske(t *testing.T) {
	s := rubniCvor(t, "laptop-baranja")
	for _, q := range []string{`CREATE TABLE roditelji_a (id TEXT PRIMARY KEY)`, `CREATE TABLE roditelji_b (id TEXT PRIMARY KEY)`, `INSERT INTO roditelji_a (id) VALUES ('r-ziv')`} {
		if _, err := s.db.ExecContext(ctxRub, q); err != nil {
			t.Fatal(err)
		}
	}
	if err := s.PrijaviBrisanje(PrijavaBrisanja{
		Za:        func(string) (KoraciKanala, bool) { return KoraciKanala{}, true },
		Spomenici: map[string]SpomenikZapisa{"roditelji_a": NasSadrzaj, "djeca_a": NasSadrzaj},
		VezeRoditelja: []VezaRoditelja{
			{Dijete: "djeca_a", Stupac: "rod_id", Roditelj: "roditelji_a"},
			{Dijete: "djeca_b", Stupac: "rod_id", Roditelj: "roditelji_b"},
		},
	}); err != nil {
		t.Fatal(err)
	}
	kanal, ured := "dnevnici/16/2026", ledger.New(s.db, "cop-osijek-ured")
	dijete := func(entitet, id, roditelj string) {
		t.Helper()
		if _, err := s.rec.RecordIn(ctxRub, s.db, kanal, entitet, id, map[string]string{"id": id, "rod_id": roditelj}); err != nil {
			t.Fatal(err)
		}
	}
	// roditelj napisan ovdje dobiva spomenik kao i svaki drugi zapis
	vlastitaVerzija(t, s, kanal, "roditelji_a", "r-nas")
	tudjiSpomenik(t, s, kanal, "roditelji_a", "r-nas")
	dijete("djeca_a", "d-nas", "r-nas")
	// roditelja nema u knjizi; roditelj je na površini
	dijete("djeca_a", "d-nema", "r-nema")
	tudjiSpomenik(t, s, kanal, "roditelji_a", "r-ziv")
	dijete("djeca_a", "d-ziv", "r-ziv")
	// obrisani roditelji dvaju entiteta, jedan s dvoje djece
	for _, x := range [][4]string{{"roditelji_b", "r-b1", "djeca_b", "d-b1"}, {"roditelji_a", "r-a1", "djeca_a", "d-a1"}} {
		tudjiSpomenik(t, s, kanal, x[0], x[1])
		dijete(x[2], x[3], x[1])
	}
	dijete("djeca_a", "d-a2", "r-a1")
	// sadržaj djeteta koji nije JSON nema roditelja
	if _, err := s.db.ExecContext(ctxRub, `INSERT INTO record_versions
		(version_id, entity, entity_id, node_id, supersedes, archived, payload, created_at, schema_version, channel)
		VALUES ('01960000-0000-7000-8000-000000000001', 'djeca_a', 'd-los', 'laptop-baranja', '', 0, '{los', '2026-05-01T00:00:00Z', 1, ?)`, kanal); err != nil {
		t.Fatal(err)
	}
	// roditelj obrisan u drugom kanalu, koji ostaje
	if _, err := ured.ArchiveIn(ctxRub, s.db, "dnevnici/3/2026", "roditelji_a", "r-drugi", map[string]string{"id": "r-drugi"}); err != nil {
		t.Fatal(err)
	}
	dijete("djeca_a", "d-drugi", "r-drugi")
	// i dijete je obrisano, pa ne treba ni spomenik roditelja
	tudjiSpomenik(t, s, kanal, "roditelji_a", "r-oba")
	dijete("djeca_a", "d-oba", "r-oba")
	tudjiSpomenik(t, s, kanal, "djeca_a", "d-oba")
	// roditelja je obrisao noviji program
	tudjiSpomenik(t, s, kanal, "roditelji_a", "r-noviji")
	dijete("djeca_a", "d-noviji", "r-noviji")
	if _, err := s.db.ExecContext(ctxRub, `UPDATE record_versions SET schema_version = 99 WHERE entity_id = 'r-noviji'`); err != nil {
		t.Fatal(err)
	}

	obrisiKanal(t, s, kanal)
	var spomenici []string
	for _, e := range []string{"roditelji_a", "roditelji_b", "djeca_a", "djeca_b"} {
		for _, v := range verzijeZapisa(t, s, e) {
			if v.Archived && v.NodeID == s.rec.Cvor() {
				spomenici = append(spomenici, v.EntityID+string(v.Payload))
			}
		}
	}
	slices.Sort(spomenici)
	treba := []string{`d-oba{"id":"d-oba","rod_id":"r-oba"}`, `r-a1{"id":"r-a1"}`, `r-b1{"id":"r-b1"}`}
	if bezNasih := slices.DeleteFunc(slices.Clone(spomenici), func(x string) bool { return strings.HasPrefix(x, "r-nas{") }); !slices.Equal(bezNasih, treba) || len(spomenici) != len(treba)+1 {
		t.Errorf("vlastiti spomenici %v", spomenici)
	}

	// greške baze zaustave brisanje
	k := uKanaluU(s, kanal, false)
	dijete("djeca_b", "d-b2", "r-b2")
	if _, err := s.db.ExecContext(ctxRub, `DROP TABLE roditelji_b`); err != nil {
		t.Fatal(err)
	}
	v := vlastitoKanala{spomenici: map[zapisKnjige]bool{}}
	if err := s.ponoviRanija(ctxRub, uTx(t, s), &v, nil, k); err == nil {
		t.Error("bez tablice roditelja")
	}
}

// Nečitljiva knjiga zaustavi svaki korak ponavljanja tuđih brisanja
func TestPonavljanjeBrisanjaNecitljivaKnjiga(t *testing.T) {
	s := rubniCvor(t, "laptop-baranja")
	if err := s.PrijaviBrisanje(PrijavaBrisanja{
		Za:            func(string) (KoraciKanala, bool) { return KoraciKanala{}, true },
		UvijekObnovi:  []string{"prijave"},
		VezeRoditelja: []VezaRoditelja{{Dijete: "djeca", Stupac: "rod_id", Roditelj: "stations"}},
	}); err != nil {
		t.Fatal(err)
	}
	tx := uTx(t, s)
	prekinut, prekini := context.WithCancel(ctxRub)
	prekini()
	k, z := uKanaluU(s, "prijave/16/2026", true), zapisVerzija{zapisKnjige{"prijave", "p-1"}, "v-1"}
	v := vlastitoKanala{spomenici: map[zapisKnjige]bool{}}
	r := ranijaBrisanja{}
	_, errRoditelj := s.obrisanRoditelj(prekinut, tx, zapisKnjige{"stations", "r-1"}, k)
	_, errDjeca := s.roditeljiVlastiteDjece(prekinut, tx, nil, k)
	_, errPrijasnji := s.spomenikPrijasnjeg(prekinut, tx, z, false)
	for opis, err := range map[string]error{
		"ranija brisanja": s.ponoviRanija(prekinut, tx, &v, nil, k),
		"jedno brisanje":  s.ponoviRanije(prekinut, tx, &v, &r, z, k),
		"roditelji":       s.ponoviBrisanjaRoditelja(prekinut, tx, &v, k),
		"roditelj":        errRoditelj,
		"djeca":           errDjeca,
		"prijašnji":       errPrijasnji,
	} {
		if !errors.Is(err, context.Canceled) {
			t.Errorf("%s: %v", opis, err)
		}
	}
}

// Kad aplikacija ne uspije složiti spomenik, ponavljanje stane s tom greškom i
// u knjigu ne upiše ništa. Zapis kojem ništa ne ostaje i verzija za koju se ne
// zna je li nastala ovdje ne dobivaju spomenik.
func TestPonavljanjeBrisanjaSpomenikNijeSlozen(t *testing.T) {
	s, kanal := rubniCvor(t, "laptop-baranja"), "vodocuvarski/16/2026"
	greska := errors.New("spomenik se ne da složiti")
	if err := s.PrijaviBrisanje(PrijavaBrisanja{
		Za:           func(string) (KoraciKanala, bool) { return KoraciKanala{}, true },
		UvijekObnovi: []string{"slozeni"},
		Spomenici: map[string]SpomenikZapisa{"zapisi": func(context.Context, *sql.Tx, ledger.Version, ledger.Version) (json.RawMessage, error) {
			return nil, greska
		}},
	}); err != nil {
		t.Fatal(err)
	}
	for _, entitet := range []string{"zapisi", "slozeni"} {
		vlastitaVerzija(t, s, kanal, entitet, "z-1")
		time.Sleep(3 * time.Millisecond)
		tudjiSpomenik(t, s, kanal, entitet, "z-1")
		time.Sleep(3 * time.Millisecond)
		tudjaVerzija(t, s, kanal, entitet, "z-1")
	}
	if _, err := s.PurgeChannel(ctxRub, kanal); !errors.Is(err, greska) {
		t.Errorf("brisanje kanala: %v", err)
	}
	if n := len(verzijeZapisa(t, s, "zapisi")); n != 3 {
		t.Errorf("u knjizi je %d verzija, treba 3", n)
	}

	tx, k := uTx(t, s), uKanaluU(s, kanal, true)
	slozeni := verzijeZapisa(t, s, "slozeni")
	z := zapisVerzija{zapisKnjige{"slozeni", "z-1"}, slozeni[1].VersionID}
	if sp, err := s.spomenikPrijasnjeg(ctxRub, tx, z, true); err != nil || len(sp.sadrzaj) != 0 {
		t.Errorf("uz drugi ključ pod istim imenom: %s %v", sp.sadrzaj, err)
	}
	nema := zapisKnjige{"zapisi", "z-nema"}
	if oznaka, obrisana, err := kojaOstaje(ctxRub, tx, zadnjaKojaOstaje, nema, k.zapisa(nema)); oznaka != "" || obrisana || err != nil {
		t.Errorf("zapis kojeg nema: %q %v %v", oznaka, obrisana, err)
	}
}

// Pregled i brisanje moraju se slagati i kad obrisani vlastiti zapis (koji je
// ured potom ponovno napisao) nosi dokument s ureda, a upiti nad record_versions
// ne smiju skenirati cijelu tablicu ni kad knjiga ima 50.000 redaka.
func TestBrisanjeKanalaDokumentObrisanoPaPonovnoIPlan(t *testing.T) {
	s := rubniCvor(t, "laptop-baranja")
	probnoBrisanje(t, s)
	sp, err := sadrzaj.Otvori("")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := sp.Zatvori(); err != nil {
			t.Error(err)
		}
	})
	s.SetSpremiste(sp)

	kanal, id := "prijave/16/2026", "p-obrisana-pa-nova"
	ured := ledger.New(s.db, "cop-osijek-ured")
	otisak, err := sp.Upisi(ctxRub, "image/jpeg", []byte("JPEG-obrisane-prijave"), "cvor:ured", sadrzaj.Veza{
		Entitet: "prijave", EntitetID: id, Uloga: "slika:1", Kanal: kanal,
	})
	if err != nil {
		t.Fatal(err)
	}
	verzija(t, s, s.rec, kanal, "prijave", id, otisak, false)
	verzija(t, s, ured, kanal, "prijave", id, otisak, true)
	verzija(t, s, ured, kanal, "prijave", id, "druga", false)
	if b := obrisiKanal(t, s, kanal); b.Dokumenata != 1 || b.OstajeDokumenata != 0 || sp.Ima(ctxRub, otisak) {
		t.Errorf("brisanje dokumenta obrisanog pa ponovno pisanog zapisa: %+v, ostao=%v", b, sp.Ima(ctxRub, otisak))
	}

	napuniOcitanjima(t, s, "ocitanja/16/2026", 50000)
	k := uKanaluU(s, "ocitanja/16/2026", false)
	zapis := k.zapisa(zapisKnjige{"prijave", id}, sql.Named("brisanje", "~"))
	for naziv, p := range map[string]struct {
		upit string
		args []any
	}{
		"tudjiSpomeniciVlastitih": {tudjiSpomeniciVlastitih, k.uGranicama},
		"ranijaTudjaBrisanja":     {ranijaTudjaBrisanja, k.uGranicama},
		"ziveVlastite":            {ziveVlastite([]string{"djeca_a", "djeca_b"}), k.uGranicama},
		"zadnjaIspredBrisanja":    {zadnjaIspredBrisanja, zapis},
		"brisanjeRoditelja":       {brisanjeRoditelja, k.zapisa(zapisKnjige{"prijave", id})},
		"dokumentZapisaKojiOstaje": {dokumentZapisaKojiOstaje, []any{sql.Named("otisak", otisak), sql.Named("entitet", "prijave"),
			sql.Named("id", id), sql.Named("cvor", s.rec.Cvor()), sql.Named("kanal", kanal)}},
	} {
		// idx_versions_arhivirane ima samo brisanja, pa ga smije proći cijelog
		plan := strings.ReplaceAll(planUpita(t, s, p.upit, p.args), "SCAN z USING INDEX idx_versions_arhivirane", "")
		if strings.Contains(strings.ReplaceAll(plan, "SCAN CONSTANT ROW", ""), "SCAN ") {
			t.Errorf("%s čita cijelu tablicu:\n%s", naziv, plan)
		}
	}
	pocetak := time.Now()
	if _, err := s.PregledBrisanja(ctxRub, "ocitanja/16/2026"); err != nil {
		t.Fatal(err)
	}
	if d := time.Since(pocetak); d > 5*time.Second {
		t.Errorf("pregled brisanja na 50.000 redaka trajao %v", d)
	}
}

// napuniOcitanjima upiše n tuđih verzija očitanja, svaku petu u drugom kanalu
func napuniOcitanjima(t *testing.T, s *Service, kanal string, n int) {
	t.Helper()
	err := s.uTransakciji(ctxRub, func(tx *sql.Tx) error {
		stmt, err := tx.PrepareContext(ctxRub, `INSERT INTO record_versions
			(version_id, entity, entity_id, node_id, supersedes, archived, payload, created_at, schema_version, channel)
			VALUES (?, 'readings', ?, 'cop-osijek-ured', '', 0, '{}', '2026-05-01T00:00:00Z', 1, ?)`)
		if err != nil {
			return err
		}
		defer stmt.Close()
		for i := range n {
			ch := kanal
			if i%5 == 0 {
				ch = "ocitanja/3/2026"
			}
			if _, err := stmt.ExecContext(ctxRub, fmt.Sprintf("01960000-%04x-7000-8000-%012x", i>>16, i), fmt.Sprintf("r-%d", i), ch); err != nil {
				return err
			}
		}
		return nil
	})
	if err == nil {
		_, err = s.db.ExecContext(ctxRub, `ANALYZE`)
	}
	if err != nil {
		t.Fatal(err)
	}
}

// planUpita je plan upita, redak po redak
func planUpita(t *testing.T, s *Service, upit string, args []any) string {
	t.Helper()
	rows, err := s.db.QueryContext(ctxRub, "EXPLAIN QUERY PLAN "+upit, args...)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	var plan strings.Builder
	for rows.Next() {
		var id, roditelj, x int
		var redak string
		if err := rows.Scan(&id, &roditelj, &x, &redak); err != nil {
			t.Fatal(err)
		}
		plan.WriteString(redak + "\n")
	}
	if err := rows.Err(); err != nil {
		t.Fatal(err)
	}
	return plan.String()
}

// Rubni slučajevi i grane grešaka za ponoviRanijePoPravilu, ozivioPoPravilu,
// prvaIspred i spomenikZaPravilo.
func TestPonoviRanijePoPraviluRubniIGreske(t *testing.T) {
	if got := prvaIspred([]ledger.Version{{VersionID: "2"}}, "1"); got != "" {
		t.Errorf("prvaIspred bez ranije verzije: %q", got)
	}
	s := rubniCvor(t, "laptop")
	s.strogiEntiteti = map[string]bool{"strogi_ent": true}
	tx := uTx(t, s)
	sp, err := s.spomenikZaPravilo(ctxRub, tx, zapisVerzija{zapisKnjige: zapisKnjige{"strogi_ent", "z1"}, verzija: "2"}, false)
	if err != nil || len(sp.sadrzaj) != 0 {
		t.Errorf("strogi entitet ne smije dobiti spomenik: %+v, %v", sp, err)
	}
	otkazan, odustani := context.WithCancel(ctxRub)
	odustani()
	z := zapisVerzija{zapisKnjige: zapisKnjige{"ocit_test", "z1"}, verzija: "2"}
	if _, _, err := s.ozivioPoPravilu(otkazan, tx, z, brisanjeKanalaU{kanal: "ocitanja/1/2026"}); err == nil {
		t.Error("ozivioPoPravilu s otkazanim kontekstom nije vratio grešku")
	}
	if _, err := s.spomenikZaPravilo(otkazan, tx, z, false); err == nil {
		t.Error("spomenikZaPravilo s otkazanim kontekstom nije vratio grešku")
	}
}
