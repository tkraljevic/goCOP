package peers_test

// Brisanje kanala na laptopu sa zapisima nastalima na njemu, koje je ured
// poslije obrisao: dnevnik, dežurstvo, upis i dnevni list. Dnevnik COP-a program otvara u zajedničkom
// kanalu, koji se ne briše; ovdje je u kanalu područja, kao dnevnik otvoren
// uz područje. Osobe su izmišljene.

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"testing"
	"time"

	"gocop/internal/ledger"
	"gocop/internal/models"
	"gocop/internal/peers"
	"gocop/internal/repository"
)

const kanalDnevnika = "dnevnici/16/2026"

// cvorSPovrsinom je čvor bez mreže koji primljeno stavlja na površinu kao
// program
func cvorSPovrsinom(t *testing.T, id string) *node {
	t.Helper()
	n := rubniCvorSBazom(t, id)
	for _, q := range []string{
		`INSERT INTO sectors (id, name, vgo_name, center_cop) VALUES ('B', 'Sektor B', 'VGO', 'COP')`,
		`INSERT INTO areas (id, sector_id, name, vgi_name) VALUES (16, 'B', 'BP 16', 'VGI')`,
	} {
		if _, err := n.db.Exec(q); err != nil {
			t.Fatal(err)
		}
	}
	n.svc.OnApplied(func(ctx context.Context, v []ledger.Version) error {
		err := repository.ApplyVersions(ctx, n.db, n.rec, v)
		if errors.Is(err, repository.ErrBezRoditelja) {
			return fmt.Errorf("%w: %w", peers.ErrBezOslonca, err)
		}
		return err
	})
	return n
}

// predaj daje čvoru b sve verzije čvora a koje on nema, kao razmjena
func predaj(t *testing.T, a, b *node) {
	t.Helper()
	granica, err := b.rec.Frontier(ctxRub)
	if err != nil {
		t.Fatal(err)
	}
	verzije, err := a.rec.Delta(ctxRub, granica, func(string) bool { return true }, 0)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := b.rec.Apply(ctxRub, verzije); err != nil {
		t.Fatal(err)
	}
	if err := repository.ApplyVersions(ctxRub, b.db, b.rec, verzije); err != nil {
		t.Fatal(err)
	}
}

// upisiDnevnik sprema dnevnik BP 16 na čvoru
func upisiDnevnik(t *testing.T, n *node, j *models.Journal) {
	t.Helper()
	if err := repository.NewJournalRepository(n.db, n.rec).SaveJournal(ctxRub, j); err != nil {
		t.Fatal(err)
	}
	time.Sleep(3 * time.Millisecond) // oznake idu redom nastanka
}

// ovjeri upisuje ovjeru dnevnika na čvoru
func ovjeri(t *testing.T, n *node, j models.Journal) {
	t.Helper()
	kad := time.Now().UTC()
	j.ZakljucioID, j.Zakljucio, j.ZakljucenoAt = "r-1", "Ana Anić", &kad
	time.Sleep(3 * time.Millisecond)
	upisiDnevnik(t, n, &j)
}

func upisiDezurstvo(t *testing.T, n *node, dnevnik string) models.Dezurstvo {
	t.Helper()
	od := time.Date(2026, 10, 21, 7, 0, 0, 0, time.UTC)
	d := models.Dezurstvo{JournalID: dnevnik, UserID: "u-1", UserName: "Ivo Ivić", Od: od, Do: od.Add(12 * time.Hour), Opis: "dežurstvo", Mjesto: models.MjestoUred}
	if err := repository.NewJournalRepository(n.db, n.rec).SaveDezurstvo(ctxRub, &d); err != nil {
		t.Fatal(err)
	}
	time.Sleep(3 * time.Millisecond)
	return d
}

// obrisiZapis upisuje na čvoru brisanje zapisa s danim sadržajem, kakvo
// šalje računalo koje novije verzije nema
func obrisiZapis(t *testing.T, n *node, kanal, entitet, id string, sadrzaj any) {
	t.Helper()
	if _, err := n.rec.ArchiveIn(ctxRub, n.db, kanal, entitet, id, sadrzaj); err != nil {
		t.Fatal(err)
	}
	time.Sleep(3 * time.Millisecond)
}

// nakonBrisanja obriše kanal na laptopu, ponovno ga pokrene i preda ono što
// zna novom računalu, koje ured ne vidi; vraća brisanje i novo računalo
func nakonBrisanja(t *testing.T, laptop *node, kanal string) (peers.Brisanje, *node) {
	t.Helper()
	pregled, err := laptop.svc.PregledBrisanja(ctxRub, kanal)
	if err != nil {
		t.Fatal(err)
	}
	b, err := laptop.svc.PurgeChannel(ctxRub, kanal)
	if err != nil || b != pregled {
		t.Fatalf("obrisano %+v, pregled %+v, %v", b, pregled, err)
	}
	ponovnoPokretanje(t, ctxRub, laptop)
	treci := cvorSPovrsinom(t, "laptop-treci")
	predaj(t, laptop, treci)
	return b, treci
}

func dnevnikBP16() models.Journal {
	return models.Journal{Kind: models.JournalKindDefense, AreaID: 16, Year: 2026, Title: "Dnevnik obrane"}
}

// Laptop ovjeri dnevnik, a ured ga bez te ovjere obriše. Brisanje za
// ovjeren dnevnik ne vrijedi, pa dnevnik ostaje i nakon brisanja kanala, na
// laptopu i na računalu koje zna samo za laptop. Dnevnik koji nije ovjeren
// ostaje obrisan.
func TestBrisanjeKanalaOvjerenDnevnik(t *testing.T) {
	for _, ovjeren := range []bool{true, false} {
		laptop, ured := cvorSPovrsinom(t, "laptop-baranja"), cvorSPovrsinom(t, "cop-osijek")
		j := dnevnikBP16()
		upisiDnevnik(t, laptop, &j)
		predaj(t, laptop, ured)
		treba := 0
		if ovjeren {
			ovjeri(t, laptop, j)
			treba = 1
		}
		obrisiZapis(t, ured, kanalDnevnika, repository.EntityJournals, j.ID, j)
		predaj(t, ured, laptop)
		b, treci := nakonBrisanja(t, laptop, kanalDnevnika)
		if b.VracaSeZapisa != treba {
			t.Errorf("ovjeren=%v: %+v", ovjeren, b)
		}
		for _, n := range []*node{laptop, treci} {
			if got := prebroji(t, n, `SELECT count(*) FROM journals WHERE zakljuceno_at IS NOT NULL`); got != treba {
				t.Errorf("ovjeren=%v, %s: ovjerenih dnevnika %d", ovjeren, n.id, got)
			}
			if got := prebroji(t, n, `SELECT count(*) FROM journals`); got != treba {
				t.Errorf("ovjeren=%v, %s: dnevnika %d", ovjeren, n.id, got)
			}
		}
	}
}

// slucajDezurstva je dežurstvo upisano na laptopu koje ured makne iz plana,
// samo ili s cijelim dnevnikom, prije nego što laptop obriše kanal
type slucajDezurstva struct {
	opis                      string
	dnevnikUreda, cijeli      bool
	ovjera                    string // laptop ovjeri dnevnik „prije” ili „poslije” micanja
	razlog, ispravljeno       bool   // ured navede razlog; laptop je dežurstvo već ispravio nakon ovjere
	prije, ostaje, broj, kraj int
}

// maknutoDezurstvo provede slučaj do trenutka prije brisanja kanala
func maknutoDezurstvo(t *testing.T, c slucajDezurstva) (laptop, ured *node, d models.Dezurstvo) {
	t.Helper()
	laptop, ured = cvorSPovrsinom(t, "laptop-baranja"), cvorSPovrsinom(t, "cop-osijek")
	j := dnevnikBP16()
	if c.dnevnikUreda {
		upisiDnevnik(t, ured, &j)
		predaj(t, ured, laptop)
	} else {
		upisiDnevnik(t, laptop, &j)
	}
	d = upisiDezurstvo(t, laptop, j.ID)
	predaj(t, laptop, ured)
	if c.ovjera == "prije" {
		ovjeri(t, laptop, j)
	}
	if c.ispravljeno {
		d.Napomena = models.TragIspravkaNakonOvjere("Ivo Ivić", time.Now(), "krivi sati") + "\n"
		if err := repository.NewJournalRepository(laptop.db, laptop.rec).SaveDezurstvo(ctxRub, &d); err != nil {
			t.Fatal(err)
		}
		time.Sleep(3 * time.Millisecond)
	}
	if c.razlog {
		predaj(t, laptop, ured) // ured ispravlja ovjeren dnevnik, pa za ovjeru zna
		d.Napomena += models.TragIspravkaNakonOvjere("Ana Anić", time.Now(), "krivo upisano")
	}
	spremiste, err := repository.NewJournalRepository(ured.db, ured.rec), error(nil)
	if c.cijeli {
		_, err = spremiste.ArhivirajDnevnik(ctxRub, &j)
	} else {
		err = spremiste.ArhivirajDezurstvo(ctxRub, &d)
	}
	if err != nil {
		t.Fatal(err)
	}
	time.Sleep(3 * time.Millisecond)
	if c.ovjera == "poslije" {
		ovjeri(t, laptop, j)
	}
	predaj(t, ured, laptop)
	return laptop, ured, d
}

// Nakon brisanja kanala dežurstvo je na laptopu i na trećem računalu u planu
// točno kad je bilo i prije njega: maknuto ostaje maknuto, a dežurstvo
// ovjerenog dnevnika maknuto bez razloga ostaje u planu. Broj uz gumb kaže
// koliko će zapisa ostati iako ih je ured obrisao. Iznimka je dežurstvo koje
// je laptop već ispravio nakon ovjere: ono se pojavi dok se kanal ponovno ne
// zaprati (repository.SpomenikDezurstva). Kad se računala razmijene i ponovno
// pokrenu, stanje je svugdje isto.
func TestBrisanjeKanalaMaknutoDezurstvo(t *testing.T) {
	for _, c := range []slucajDezurstva{
		{opis: "neovjeren dnevnik laptopa"},
		{opis: "neovjeren dnevnik ureda", dnevnikUreda: true},
		{opis: "cijeli neovjeren dnevnik laptopa", cijeli: true},
		{opis: "cijeli neovjeren dnevnik ureda", dnevnikUreda: true, cijeli: true},
		{opis: "ovjeren, bez razloga", ovjera: "prije", prije: 1, ostaje: 1, broj: 1, kraj: 1},
		{opis: "ovjeren, uz razlog", ovjera: "prije", razlog: true},
		{opis: "ovjeren, uz razlog, a laptop ga je već ispravio", ovjera: "prije", razlog: true, ispravljeno: true, ostaje: 1, broj: 1},
		{opis: "maknuto prije ovjere", ovjera: "poslije"},
		// uz dežurstvo ostaje i dnevnik, pa je broj 2
		{opis: "cijeli ovjeren dnevnik laptopa", cijeli: true, ovjera: "prije", prije: 1, ostaje: 1, broj: 2, kraj: 1},
		{opis: "cijeli dnevnik ureda, ovjerio laptop", dnevnikUreda: true, cijeli: true, ovjera: "prije", prije: 1, ostaje: 1, broj: 2, kraj: 1},
	} {
		t.Run(c.opis, func(t *testing.T) {
			laptop, ured, d := maknutoDezurstvo(t, c)
			uPlanu := func(kada string, treba int, racunala ...*node) {
				t.Helper()
				for _, n := range racunala {
					if got := prebroji(t, n, `SELECT count(*) FROM dezurstva WHERE id = ?`, d.ID); got != treba {
						t.Errorf("%s, %s: dežurstava %d, treba %d", kada, n.id, got, treba)
					}
				}
			}
			ponovnoPokretanje(t, ctxRub, laptop)
			uPlanu("prije brisanja kanala", c.prije, laptop)
			uPlanu("nakon micanja", 0, ured)
			b, treci := nakonBrisanja(t, laptop, kanalDnevnika)
			if b.VracaSeZapisa != c.broj {
				t.Errorf("brisanje: %+v, treba %d", b, c.broj)
			}
			uPlanu("nakon brisanja kanala", c.ostaje, laptop, treci)
			predaj(t, laptop, ured)
			predaj(t, ured, laptop)
			predaj(t, ured, treci)
			for _, n := range []*node{laptop, ured, treci} {
				ponovnoPokretanje(t, ctxRub, n)
			}
			uPlanu("na kraju", c.kraj, laptop, ured, treci)
		})
	}
}

// Dnevnik ovjeri treće računalo, a laptop za ovjeru ne zna. Ured, koji za nju
// također ne zna, makne dežurstvo bez razloga, i laptop zatim obriše kanal.
// Kad se sva tri računala razmijene, dežurstvo je u planu svugdje. Dok treće
// računalo ima samo laptopov spomenik, a uredovo brisanje još nije stiglo,
// dežurstva kod njega nema: poznato ograničenje.
func TestBrisanjeKanalaLaptopNeZnaZaOvjeru(t *testing.T) {
	laptop, ured, treci := cvorSPovrsinom(t, "laptop-baranja"), cvorSPovrsinom(t, "cop-osijek"), cvorSPovrsinom(t, "cop-treci")
	j := dnevnikBP16()
	upisiDnevnik(t, laptop, &j)
	d := upisiDezurstvo(t, laptop, j.ID)
	predaj(t, laptop, ured)
	predaj(t, laptop, treci)
	ovjeri(t, treci, j)
	if err := repository.NewJournalRepository(ured.db, ured.rec).ArhivirajDezurstvo(ctxRub, &d); err != nil {
		t.Fatal(err)
	}
	time.Sleep(3 * time.Millisecond)
	predaj(t, ured, laptop)
	if b, _ := nakonBrisanja(t, laptop, kanalDnevnika); b.VracaSeZapisa != 0 {
		t.Errorf("brisanje: %+v", b)
	}
	predaj(t, laptop, treci)
	predaj(t, ured, treci)
	if n := prebroji(t, treci, `SELECT count(*) FROM dezurstva`); n != 1 {
		t.Errorf("treće računalo nakon uredova brisanja: dežurstava %d", n)
	}
	predaj(t, treci, laptop)
	predaj(t, treci, ured)
	for _, n := range []*node{laptop, ured, treci} {
		ponovnoPokretanje(t, ctxRub, n)
		if got := prebroji(t, n, `SELECT count(*) FROM dezurstva`); got != 1 {
			t.Errorf("na kraju, %s: dežurstava %d", n.id, got)
		}
	}
}

// Ured obriše cijeli dnevnik koji je s listom, upisom i dežurstvom nastao na
// laptopu. Ako ga je laptop u međuvremenu ovjerio, ostaje sve, i nakon
// brisanja kanala. Ako nije, na laptopu, na trećem računalu i u uredu nema
// ničega. Isto je i kad se poslije razmijene i ponovno pokrenu.
func TestBrisanjeKanalaObrisanCijeliDnevnik(t *testing.T) {
	for _, ovjeren := range []bool{true, false} {
		t.Run(fmt.Sprintf("ovjeren=%v", ovjeren), func(t *testing.T) {
			laptop, ured := cvorSPovrsinom(t, "laptop-baranja"), cvorSPovrsinom(t, "cop-osijek")
			j := dnevnikBP16()
			upisiDnevnik(t, laptop, &j)
			upisiDezurstvo(t, laptop, j.ID)
			spremiste, dan := repository.NewJournalRepository(laptop.db, laptop.rec), time.Date(2026, 10, 21, 0, 0, 0, 0, time.UTC)
			list := models.JournalSheet{JournalID: j.ID, Date: dan}
			if err := spremiste.SaveSheet(ctxRub, &list); err != nil {
				t.Fatal(err)
			}
			upis := models.JournalEntry{JournalID: j.ID, Date: dan, Kind: models.EntryKindNote, Text: "dojava", UserID: "u-1", UserName: "Ivo Ivić"}
			if err := spremiste.SaveEntry(ctxRub, &upis); err != nil {
				t.Fatal(err)
			}
			time.Sleep(3 * time.Millisecond)
			predaj(t, laptop, ured)
			treba := 0
			if ovjeren {
				ovjeri(t, laptop, j)
				treba = 1
			}
			if _, err := repository.NewJournalRepository(ured.db, ured.rec).ArhivirajDnevnik(ctxRub, &j); err != nil {
				t.Fatal(err)
			}
			time.Sleep(3 * time.Millisecond)
			predaj(t, ured, laptop)
			_, treci := nakonBrisanja(t, laptop, kanalDnevnika)
			provjeri := func(kad string, racunala ...*node) {
				t.Helper()
				for _, n := range racunala {
					for _, tablica := range []string{"journals", "journal_sheets", "journal_entries", "dezurstva"} {
						if got := prebroji(t, n, `SELECT count(*) FROM `+tablica); got != treba {
							t.Errorf("%s, %s, %s: %d, treba %d", kad, n.id, tablica, got, treba)
						}
					}
				}
			}
			provjeri("nakon brisanja kanala", laptop, treci)
			predaj(t, laptop, ured)
			provjeri("nakon razmjene", ured)
			predaj(t, ured, laptop)
			predaj(t, ured, treci)
			for _, n := range []*node{laptop, treci, ured} {
				ponovnoPokretanje(t, ctxRub, n)
			}
			provjeri("nakon ponovnog pokretanja", laptop, treci, ured)
		})
	}
}

// Računalo je nakon gubitka baze svoj upis dobilo natrag razmjenom, a
// dnevnik je iz ureda. Kad ured upis obriše, a računalo zatim obriše kanal,
// upis nema dnevnika na koji bi stao. To nije greška, a pregled ga broji.
func TestBrisanjeKanalaUpisBezDnevnika(t *testing.T) {
	prije, ured := cvorSPovrsinom(t, "laptop-baranja"), cvorSPovrsinom(t, "cop-osijek")
	j := dnevnikBP16()
	upisiDnevnik(t, ured, &j)
	predaj(t, ured, prije)
	e := models.JournalEntry{JournalID: j.ID, Date: time.Date(2026, 10, 21, 0, 0, 0, 0, time.UTC), Kind: models.EntryKindNote, Text: "dojava", UserID: "u-1", UserName: "Ivo Ivić"}
	if err := repository.NewJournalRepository(prije.db, prije.rec).SaveEntry(ctxRub, &e); err != nil {
		t.Fatal(err)
	}
	time.Sleep(3 * time.Millisecond)
	predaj(t, prije, ured)
	obrisiZapis(t, ured, kanalDnevnika, repository.EntityJournalEntries, e.ID, e)

	laptop := cvorSPovrsinom(t, "laptop-baranja")
	predaj(t, ured, laptop)
	b, err := laptop.svc.PurgeChannel(ctxRub, kanalDnevnika)
	if err != nil || b.VracaSeZapisa != 1 {
		t.Fatalf("brisanje: %+v, %v", b, err)
	}
	if n := prebroji(t, laptop, `SELECT count(*) FROM journal_entries`) + prebroji(t, laptop, `SELECT count(*) FROM journals`); n != 0 {
		t.Errorf("na površini je %d zapisa bez dnevnika", n)
	}
}

// Ured obriše Ivin nacrt ne znajući za bilješku koju je rukovoditelj poslije
// upisao na laptopu. Bilješka ostaje na praznom nacrtu, i nakon brisanja
// kanala: tekst nacrta se ne vraća, a bilješka se ne gubi.
func TestBrisanjeKanalaBiljeskaZaKojuBrisanjeNeZna(t *testing.T) {
	laptop, ured := cvorSPovrsinom(t, "laptop-baranja"), cvorSPovrsinom(t, "cop-osijek")
	kanal := ledger.ChannelFor(ledger.ChannelVodocuvar, 16, 2026)
	rl := repository.NewVodocuvarRepository(laptop.db, laptop.rec)
	l := listIve("obilazak nasipa")
	kad := time.Date(2026, 10, 14, 9, 0, 0, 0, time.UTC)
	l.NapisanoAt = &kad
	if err := rl.Save(ctxRub, l); err != nil {
		t.Fatal(err)
	}
	predaj(t, laptop, ured)
	l.Upisi = append(l.Upisi, models.UpisRukovoditelja{UserID: "r-1", Ime: "Ana Anić", Kad: kad.Add(time.Hour), Tekst: "provjeriti čep"})
	time.Sleep(3 * time.Millisecond)
	if err := rl.Save(ctxRub, l); err != nil {
		t.Fatal(err)
	}
	time.Sleep(3 * time.Millisecond)
	if err := repository.NewVodocuvarRepository(ured.db, ured.rec).Delete(ctxRub, l.ID); err != nil {
		t.Fatal(err)
	}
	predaj(t, ured, laptop)
	samoBiljeska := func(kada string, n *node) {
		t.Helper()
		listovi, err := repository.NewVodocuvarRepository(n.db, n.rec).ListoviDana(ctxRub, vodocuvarBP16, danObilaska)
		if err != nil || len(listovi) != 1 || listovi[0].Opis != "" || len(listovi[0].Upisi) != 1 || listovi[0].Upisi[0].Tekst != "provjeriti čep" {
			t.Errorf("%s, %s: listovi %+v, %v", kada, n.id, listovi, err)
		}
	}
	samoBiljeska("prije brisanja kanala", laptop)
	_, treci := nakonBrisanja(t, laptop, kanal)
	samoBiljeska("nakon brisanja kanala", laptop)
	samoBiljeska("nakon brisanja kanala", treci)
}

// Tuđe brisanje dnevnog lista ili njegova izvornika koje se ne da pročitati
// ne zaustavi brisanje kanala: zapis se vraća, i pregled to kaže.
func TestBrisanjeKanalaNecitljivoTudjeBrisanje(t *testing.T) {
	kanal := ledger.ChannelFor(ledger.ChannelVodocuvar, 16, 2026)
	for _, c := range []struct{ entitet, nas, tudje string }{
		{repository.EntityVodocuvarski, `{"id":"l-1"}`, `{"upisi":3}`},
		{repository.EntityVodocuvarski, `{"id":"l-1"}`, `[]`},
		{repository.EntityVodocuvarskiIzvornici, `{"list_id":"l-1"}`, `{"predano_at":"jučer"}`},
		{repository.EntityVodocuvarskiIzvornici, `{"list_id":"l-1"}`, `[]`},
	} {
		laptop, ured := rubniCvorSBazom(t, "laptop-baranja"), rubniCvorSBazom(t, "cop-osijek")
		nase, err := laptop.rec.RecordIn(ctxRub, laptop.db, kanal, c.entitet, "l-1", json.RawMessage(c.nas))
		if err != nil {
			t.Fatal(err)
		}
		time.Sleep(3 * time.Millisecond)
		obrisiZapis(t, ured, kanal, c.entitet, "l-1", json.RawMessage(c.tudje))
		verzije, err := ured.rec.Delta(ctxRub, nil, func(string) bool { return true }, 0)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := laptop.rec.Apply(ctxRub, verzije); err != nil {
			t.Fatal(err)
		}
		if b := obrisiKanal(t, laptop, kanal); b.VracaSeZapisa != 1 || b.Verzija != 1 {
			t.Errorf("%s, brisanje %s: %+v", c.entitet, c.tudje, b)
		}
		if v, err := laptop.rec.Latest(ctxRub, c.entitet, "l-1"); err != nil || v.VersionID != nase {
			t.Errorf("%s, brisanje %s: zadnja verzija %+v, %v", c.entitet, c.tudje, v, err)
		}
	}
}
