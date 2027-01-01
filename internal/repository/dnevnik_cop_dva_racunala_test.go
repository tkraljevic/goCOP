package repository

import (
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"gocop/internal/ledger"
	"gocop/internal/models"
)

// Naslovnica dnevnika COP-a na dva ili tri računala: dežurni i ostala polja
// naslovnice spajaju se odvojeno po zadnjoj svjesnoj izmjeni (Supersedes),
// dok ovjereni dnevnik zadržava prednost iz apply_dnevnik_ovjera.go.

func noviDnevnikCOP(t *testing.T, c *cvor) *models.Journal {
	t.Helper()
	pocetak := time.Date(2026, 9, 18, 0, 0, 0, 0, models.Zagreb)
	j := &models.Journal{
		CentarSektor: "B",
		Kind:         models.JournalKindDefense,
		Title:        "Dnevnik COP-a, 2026.",
		Year:         2026,
		StartedAt:    &pocetak,
		Notes:        "početna napomena",
		CreatedBy:    "u-uprava",
	}
	nuzno(t, NewJournalRepository(c.db, c.rec).SaveJournal(ctxRaz, j))
	return j
}

func izmijeniDnevnik(t *testing.T, c *cvor, id string, f func(*models.Journal)) {
	t.Helper()
	repo := NewJournalRepository(c.db, c.rec)
	j, err := repo.GetJournal(ctxRaz, id)
	nuzno(t, err)
	if j == nil {
		t.Fatalf("dnevnik %s ne postoji na %s", id, c.ime)
	}
	f(j)
	nuzno(t, repo.SaveJournal(ctxRaz, j))
}

func preuzmiDezurnog(id, ime string, od time.Time) func(*models.Journal) {
	return func(j *models.Journal) {
		t := od.In(models.Zagreb)
		j.DezurniID, j.DezurniIme, j.DezurniOd = id, ime, &t
	}
}

func predajDezurnog() func(*models.Journal) {
	return func(j *models.Journal) {
		j.DezurniID, j.DezurniIme, j.DezurniOd = "", "", nil
	}
}

func izmijeniNaslovnicu(naslov, napomena string, kraj *time.Time) func(*models.Journal) {
	return func(j *models.Journal) {
		j.Title, j.Notes, j.EndedAt = naslov, napomena, kraj
	}
}

func opisDnevnika(t *testing.T, c *cvor, id string) string {
	t.Helper()
	j, err := NewJournalRepository(c.db, c.rec).GetJournal(ctxRaz, id)
	nuzno(t, err)
	if j == nil {
		return "nema dnevnika"
	}
	fmtV := func(v *time.Time) string {
		if v == nil {
			return "-"
		}
		return v.UTC().Format(time.RFC3339Nano)
	}
	return fmt.Sprintf("%s|%s|%s|%s|%s|%s", j.Title, j.Notes, fmtV(j.EndedAt), j.DezurniID, j.DezurniIme, fmtV(j.DezurniOd))
}

func TestDnevnikCOPSDvaRacunala(t *testing.T) {
	od1 := time.Date(2026, 9, 20, 8, 0, 0, 0, models.Zagreb)
	kraj := time.Date(2026, 9, 22, 0, 0, 0, 0, models.Zagreb)
	htioOd1 := od1.UTC().Format(time.RFC3339Nano)
	htioKraj := kraj.UTC().Format(time.RFC3339Nano)

	type korak struct {
		racunalo int
		f        func(*models.Journal)
	}
	for _, s := range []struct {
		opis        string
		pocetniDez  bool
		koraci      []korak
		htio        string
		ocekVerzija int
	}{
		{
			"preuzimanje dežurstva pa izmjena naslovnice na drugom računalu",
			false,
			[]korak{
				{0, preuzmiDezurnog("u-ana", "Ana Dežurna", od1)},
				{1, izmijeniNaslovnicu("Dnevnik COP-a — jesen", "nova napomena", &kraj)},
			},
			"Dnevnik COP-a — jesen|nova napomena|" + htioKraj + "|u-ana|Ana Dežurna|" + htioOd1,
			3,
		},
		{
			"izmjena naslovnice pa preuzimanje dežurstva na drugom računalu",
			false,
			[]korak{
				{1, izmijeniNaslovnicu("Dnevnik COP-a — jesen", "nova napomena", &kraj)},
				{0, preuzmiDezurnog("u-ana", "Ana Dežurna", od1)},
			},
			"Dnevnik COP-a — jesen|nova napomena|" + htioKraj + "|u-ana|Ana Dežurna|" + htioOd1,
			3,
		},
		{
			"predaja dežurstva pa izmjena naslovnice na drugom računalu",
			true,
			[]korak{
				{0, predajDezurnog()},
				{1, izmijeniNaslovnicu("Dnevnik COP-a — zaključen", "gotovo", &kraj)},
			},
			"Dnevnik COP-a — zaključen|gotovo|" + htioKraj + "|||-",
			4,
		},
		{
			"izmjena naslovnice pa predaja dežurstva na drugom računalu",
			true,
			[]korak{
				{1, izmijeniNaslovnicu("Dnevnik COP-a — zaključen", "gotovo", &kraj)},
				{0, predajDezurnog()},
			},
			"Dnevnik COP-a — zaključen|gotovo|" + htioKraj + "|||-",
			4,
		},
	} {
		t.Run(s.opis, func(t *testing.T) {
			sNedovrsenima(t)
			predlozak := noviCvor(t, "predlozak")
			a := kopijaCvora(t, predlozak, "ured")
			b := kopijaCvora(t, predlozak, "teren")
			naRedom := kopijaCvora(t, predlozak, "redom")
			naObrnuto := kopijaCvora(t, predlozak, "obrnuto")
			racunala := []*cvor{a, b}

			j := noviDnevnikCOP(t, a)
			if s.pocetniDez {
				izmijeniDnevnik(t, a, j.ID, preuzmiDezurnog("u-ana", "Ana Dežurna", od1))
			}
			uObaSmjera(t, a, b)
			for _, k := range s.koraci {
				izmijeniDnevnik(t, racunala[k.racunalo], j.ID, k.f)
			}
			uObaSmjera(t, a, b)
			sve, err := a.rec.History(ctxRaz, EntityJournals, j.ID)
			nuzno(t, err)
			for _, v := range slices.Backward(sve) {
				nuzno(t, primiPaket(t, naRedom, v))
			}
			for _, v := range sve {
				nuzno(t, primiPaket(t, naObrnuto, v))
			}
			// ponovljeno primanje
			for _, v := range sve {
				nuzno(t, primiPaket(t, naObrnuto, v))
			}
			for _, c := range []*cvor{a, b, naRedom, naObrnuto} {
				if got := opisDnevnika(t, c, j.ID); got != s.htio {
					t.Errorf("%s nakon razmjene:\n%s\nočekivano:\n%s", c.ime, got, s.htio)
				}
				if n := verzijaZapisa(t, c.db, EntityJournals, j.ID); n != s.ocekVerzija {
					t.Errorf("%s ima %d verzija, očekivano %d (primanje ne piše nove verzije)", c.ime, n, s.ocekVerzija)
				}
				_, err := ponovnoPokretanje(t, c)
				nuzno(t, err)
				if got := opisDnevnika(t, c, j.ID); got != s.htio {
					t.Errorf("%s nakon obnove:\n%s\nočekivano:\n%s", c.ime, got, s.htio)
				}
				_, err = SazmiKnjigu(ctxRaz, c.db, c.rec, time.Now().Add(time.Hour))
				nuzno(t, err)
				_, err = ponovnoPokretanje(t, c)
				nuzno(t, err)
				if got := opisDnevnika(t, c, j.ID); got != s.htio {
					t.Errorf("%s nakon sažimanja i obnove:\n%s\nočekivano:\n%s", c.ime, got, s.htio)
				}
			}
		})
	}
}

func TestDnevnikCOPTriRacunalaSviRedoslijedi(t *testing.T) {
	sNedovrsenima(t)
	predlozak := noviCvor(t, "predlozak")
	a, b, c := kopijaCvora(t, predlozak, "ured"), kopijaCvora(t, predlozak, "teren"), kopijaCvora(t, predlozak, "centar")
	j := noviDnevnikCOP(t, a)
	uObaSmjera(t, a, b)
	uObaSmjera(t, a, c)

	od1 := time.Date(2026, 9, 20, 8, 0, 0, 0, models.Zagreb)
	od2 := time.Date(2026, 9, 20, 14, 0, 0, 0, models.Zagreb)
	kraj := time.Date(2026, 9, 22, 0, 0, 0, 0, models.Zagreb)
	izmijeniDnevnik(t, a, j.ID, preuzmiDezurnog("u-ana", "Ana Dežurna", od1))
	izmijeniDnevnik(t, b, j.ID, izmijeniNaslovnicu("Dnevnik COP-a — val", "druga napomena", &kraj))
	izmijeniDnevnik(t, c, j.ID, preuzmiDezurnog("u-ivo", "Ivo Dežurni", od2))
	for range 2 {
		uObaSmjera(t, a, b)
		uObaSmjera(t, b, c)
		uObaSmjera(t, c, a)
	}
	htio := "Dnevnik COP-a — val|druga napomena|" + kraj.UTC().Format(time.RFC3339Nano) + "|u-ivo|Ivo Dežurni|" + od2.UTC().Format(time.RFC3339Nano)
	sve, err := a.rec.History(ctxRaz, EntityJournals, j.ID)
	nuzno(t, err)
	if len(sve) != 4 {
		t.Fatalf("očekivano 4 verzije, ima %d", len(sve))
	}
	for i, red := range sviRedoslijedi(len(sve)) {
		svjezi := kopijaCvora(t, predlozak, fmt.Sprintf("red-%d", i))
		for _, k := range red {
			nuzno(t, primiPaket(t, svjezi, sve[k]))
		}
		if got := opisDnevnika(t, svjezi, j.ID); got != htio {
			t.Errorf("redoslijed %v:\n%s\nhtio:\n%s", red, got, htio)
		}
	}
}

func TestDnevnikCOPPredajaNakonSpajanjaISazimanje(t *testing.T) {
	sNedovrsenima(t)
	predlozak := noviCvor(t, "predlozak")
	a, b, c := kopijaCvora(t, predlozak, "ured"), kopijaCvora(t, predlozak, "teren"), kopijaCvora(t, predlozak, "centar")
	j := noviDnevnikCOP(t, a)
	uObaSmjera(t, a, b)
	uObaSmjera(t, a, c)

	od1 := time.Date(2026, 9, 20, 8, 0, 0, 0, models.Zagreb)
	izmijeniDnevnik(t, a, j.ID, preuzmiDezurnog("u-ana", "Ana Dežurna", od1))
	izmijeniDnevnik(t, b, j.ID, izmijeniNaslovnicu("Dnevnik COP-a — 2", "prva izmjena", nil))
	uObaSmjera(t, a, b)

	// na b je zadnja verzija u knjizi bez dežurnog, a površina ima Anu;
	// predaja na b mora zapisati spojeno stanje i ostati bez dežurnog, a
	// istodobna izmjena napomene na a mora ostati sačuvana (oba pišu zapis spajanja)
	izmijeniDnevnik(t, b, j.ID, predajDezurnog())
	izmijeniDnevnik(t, a, j.ID, izmijeniNaslovnicu("Dnevnik COP-a — 3", "druga izmjena", nil))

	_, err := SazmiKnjigu(ctxRaz, b.db, b.rec, time.Now().Add(time.Hour))
	nuzno(t, err)
	for range 2 {
		uObaSmjera(t, a, b)
		uObaSmjera(t, b, c)
		uObaSmjera(t, c, a)
	}
	htio := "Dnevnik COP-a — 3|druga izmjena|-|||-"
	for _, x := range []*cvor{a, b, c} {
		if got := opisDnevnika(t, x, j.ID); got != htio {
			t.Errorf("%s: %s, htio %s", x.ime, got, htio)
		}
		_, err := SazmiKnjigu(ctxRaz, x.db, x.rec, time.Now().Add(time.Hour))
		nuzno(t, err)
		_, err = ponovnoPokretanje(t, x)
		nuzno(t, err)
		if got := opisDnevnika(t, x, j.ID); got != htio {
			t.Errorf("%s nakon sažimanja i obnove: %s, htio %s", x.ime, got, htio)
		}
	}
}

func TestDnevnikCOPOvjerenObrisanINecitljiv(t *testing.T) {
	sNedovrsenima(t)
	predlozak := noviCvor(t, "predlozak")

	// ovjeren dnevnik ima prednost i kad drugo računalo naknadno preuzme dežurstvo
	a, b := kopijaCvora(t, predlozak, "ured"), kopijaCvora(t, predlozak, "teren")
	j := noviDnevnikCOP(t, a)
	uObaSmjera(t, a, b)
	kraj := time.Date(2026, 9, 22, 0, 0, 0, 0, models.Zagreb)
	ovjera := time.Date(2026, 9, 22, 15, 0, 0, 0, time.UTC)
	izmijeniDnevnik(t, a, j.ID, func(x *models.Journal) {
		x.EndedAt = &kraj
		x.ZakljucioID, x.Zakljucio, x.ZakljucenoAt = "u-voditelj", "Pero Voditelj", &ovjera
	})
	od := time.Date(2026, 9, 23, 8, 0, 0, 0, models.Zagreb)
	izmijeniDnevnik(t, b, j.ID, preuzmiDezurnog("u-ana", "Ana Dežurna", od))
	uObaSmjera(t, a, b)
	for _, x := range []*cvor{a, b} {
		got, err := NewJournalRepository(x.db, x.rec).GetJournal(ctxRaz, j.ID)
		nuzno(t, err)
		if !got.Ovjeren() || got.NetkoDezura() {
			t.Errorf("%s: ovjeren dnevnik je promijenjen: ovjeren=%v dezura=%v", x.ime, got.Ovjeren(), got.NetkoDezura())
		}
	}

	// brisanje neovjerenog dnevnika poslije preuzimanja dežurstva ostaje obrisano
	c, d := kopijaCvora(t, predlozak, "brise"), kopijaCvora(t, predlozak, "dezura")
	j2 := noviDnevnikCOP(t, c)
	uObaSmjera(t, c, d)
	izmijeniDnevnik(t, d, j2.ID, preuzmiDezurnog("u-ana", "Ana Dežurna", od))
	_, err := NewJournalRepository(c.db, c.rec).ArhivirajDnevnik(ctxRaz, j2)
	nuzno(t, err)
	uObaSmjera(t, d, c)
	for _, x := range []*cvor{c, d} {
		if got := opisDnevnika(t, x, j2.ID); got != "nema dnevnika" {
			t.Errorf("%s: obrisan dnevnik vratio se: %s", x.ime, got)
		}
		_, err := ponovnoPokretanje(t, x)
		nuzno(t, err)
		if got := opisDnevnika(t, x, j2.ID); got != "nema dnevnika" {
			t.Errorf("%s nakon obnove: %s", x.ime, got)
		}
	}

	// nečitljiva starija verzija preskače se, a nečitljiva zadnja javlja grešku
	e := kopijaCvora(t, predlozak, "necitljiv")
	pocetak := time.Date(2026, 9, 18, 0, 0, 0, 0, models.Zagreb)
	osnova := models.Journal{ID: vid(700), CentarSektor: "B", Kind: models.JournalKindDefense, Title: "COP", Year: 2026, StartedAt: &pocetak}
	los := verzijaZa(t, EntityJournals, osnova.ID, vid(1), osnova)
	los.Payload = []byte(strings.Replace(string(los.Payload), `"year":2026`, `"year":"dvadeset"`, 1))
	sDez := osnova
	sDez.DezurniID, sDez.DezurniIme, sDez.DezurniOd = "u-ana", "Ana Dežurna", &od
	vDez := verzijaZa(t, EntityJournals, osnova.ID, vid(2), sDez)
	sNas := osnova
	sNas.Title = "COP — ispravljeno"
	vNas := verzijaZa(t, EntityJournals, osnova.ID, vid(3), sNas)
	for _, v := range []ledger.Version{vNas, los, vDez} {
		nuzno(t, primiPaket(t, e, v))
	}
	got, err := NewJournalRepository(e.db, e.rec).GetJournal(ctxRaz, osnova.ID)
	nuzno(t, err)
	if got == nil || got.Title != "COP — ispravljeno" || got.DezurniID != "u-ana" {
		t.Errorf("nečitljiva starija verzija poremetila je spajanje: %+v", got)
	}
	kriva := los
	kriva.EntityID, kriva.VersionID = vid(701), vid(4)
	if err := primiPaket(t, e, kriva); err == nil {
		t.Error("nečitljiva zadnja verzija prošla je bez greške")
	}
}

func TestDnevnikCOPJednoRacunaloIstoKaoPrije(t *testing.T) {
	sNedovrsenima(t)
	a := noviCvor(t, "ured")
	j := noviDnevnikCOP(t, a)
	od1 := time.Date(2026, 9, 20, 8, 0, 0, 0, models.Zagreb)
	kraj := time.Date(2026, 9, 22, 0, 0, 0, 0, models.Zagreb)
	izmijeniDnevnik(t, a, j.ID, preuzmiDezurnog("u-ana", "Ana Dežurna", od1))
	izmijeniDnevnik(t, a, j.ID, izmijeniNaslovnicu("Dnevnik COP-a — 2", "dopuna", nil))
	izmijeniDnevnik(t, a, j.ID, predajDezurnog())
	izmijeniDnevnik(t, a, j.ID, izmijeniNaslovnicu("Dnevnik COP-a — 2", "završeno", &kraj))
	if n := verzijaZapisa(t, a.db, EntityJournals, j.ID); n != 5 {
		t.Fatalf("na jednom računalu upisano %d verzija, očekivano 5", n)
	}
	htio := "Dnevnik COP-a — 2|završeno|" + kraj.UTC().Format(time.RFC3339Nano) + "|||-"
	if got := opisDnevnika(t, a, j.ID); got != htio {
		t.Errorf("na jednom računalu: %s, htio %s", got, htio)
	}
}

func TestDnevnikCOPIzmijeniDnevnikIGreske(t *testing.T) {
	sNedovrsenima(t)
	a := noviCvor(t, "ured")
	repo := NewJournalRepository(a.db, a.rec)
	j := noviDnevnikCOP(t, a)
	od := time.Date(2026, 9, 20, 9, 0, 0, 0, models.Zagreb)

	// IzmijeniDnevnik čita svježi dnevnik u transakciji i čuva polja koja nije dirao
	_, err := repo.IzmijeniDnevnik(ctxRaz, j.ID, func(cur *models.Journal) error {
		cur.DezurniID, cur.DezurniIme, cur.DezurniOd = "u-ana", "Ana Dežurna", &od
		return nil
	})
	nuzno(t, err)
	novi, err := repo.IzmijeniDnevnik(ctxRaz, j.ID, func(cur *models.Journal) error {
		cur.Title = "Dnevnik COP-a — svježe"
		return nil
	})
	nuzno(t, err)
	if novi.DezurniID != "u-ana" || novi.Title != "Dnevnik COP-a — svježe" {
		t.Fatalf("IzmijeniDnevnik: %+v", novi)
	}
	// nepostojeći dnevnik javlja ErrDnevnikNijePronaden
	if _, err := repo.IzmijeniDnevnik(ctxRaz, "nepostojeci", func(*models.Journal) error { return nil }); err != ErrDnevnikNijePronaden {
		t.Errorf("nepostojeći dnevnik: %v", err)
	}
	// isto UpdatedAt kao zatečeno pomiče se za 1 ns
	zateceni, err := repo.GetJournal(ctxRaz, j.ID)
	nuzno(t, err)
	tx, err := a.db.BeginTx(ctxRaz, nil)
	nuzno(t, err)
	nuzno(t, repo.zabiljeziSpojeniDnevnik(ctxRaz, tx, journalChannel(zateceni), zateceni))
	nuzno(t, tx.Rollback())

	// rubovi dnevnikIzPovijesti i kanalSlozenogDnevnika
	ovjLos := ledger.Version{VersionID: "v1", Entity: EntityJournals, EntityID: j.ID, Channel: "ch-ovj",
		Payload: []byte(`{"zakljuceno_at":"2026-09-22T12:00:00Z","year":"krivo"}`)}
	gotJ, gotCh := dnevnikIzPovijesti([]ledger.Version{ovjLos}, "ch-pad", *zateceni)
	if gotJ.ID != zateceni.ID || gotCh != "ch-pad" {
		t.Errorf("nečitljiva ovjera: %+v %q", gotJ, gotCh)
	}
	arh := ledger.Version{VersionID: "v1", Archived: true, Payload: []byte(`{}`)}
	gotJ, gotCh = dnevnikIzPovijesti([]ledger.Version{arh}, "ch-arh", *zateceni)
	if gotJ.ID != zateceni.ID || gotCh != "ch-arh" {
		t.Errorf("samo arhivirana verzija: %+v %q", gotJ, gotCh)
	}
	if ch := kanalSlozenogDnevnika([]verzijaDijela[models.Journal]{{Version: ledger.Version{Channel: ""}}}); ch != "" {
		t.Errorf("prazan kanal složenog dnevnika: %q", ch)
	}

	// kvar baze pri spremanju i primjeni
	b := noviCvor(t, "kvar")
	j2 := noviDnevnikCOP(t, b)
	v, err := b.rec.Latest(ctxRaz, EntityJournals, j2.ID)
	nuzno(t, err)
	_, err = b.db.Exec(`CREATE TRIGGER kvar_dnevnik BEFORE UPDATE ON journals BEGIN SELECT RAISE(ABORT, 'kvar'); END`)
	nuzno(t, err)
	if _, err := NewJournalRepository(b.db, b.rec).IzmijeniDnevnik(ctxRaz, j2.ID, func(x *models.Journal) error {
		x.Title = "ne prolazi"
		return nil
	}); err == nil {
		t.Error("spremanje uz kvar tablice journals prošlo je bez greške")
	}
	_, err = b.db.Exec(`DROP TRIGGER kvar_dnevnik; CREATE TRIGGER kvar_knjiga BEFORE INSERT ON record_versions BEGIN SELECT RAISE(ABORT, 'kvar'); END`)
	nuzno(t, err)
	if err := NewJournalRepository(b.db, b.rec).SaveJournal(ctxRaz, j2); err == nil {
		t.Error("SaveJournal uz odbijen upis u knjigu prošao je bez greške")
	}
	_, err = b.db.Exec(`DROP TRIGGER kvar_knjiga; ALTER TABLE record_versions RENAME TO rv_proba`)
	nuzno(t, err)
	if _, err := NewJournalRepository(b.db, b.rec).IzmijeniDnevnik(ctxRaz, j2.ID, func(*models.Journal) error { return nil }); err == nil {
		t.Error("spremanje bez knjige prošlo je bez greške")
	}
	tx2, err := b.db.BeginTx(ctxRaz, nil)
	nuzno(t, err)
	defer tx2.Rollback()
	if err := primijeniDnevnik(ctxRaz, tx2, *v); err == nil {
		t.Error("primijeniDnevnik bez knjige prošlo je bez greške")
	}
	b.db.Close()
	if _, err := NewJournalRepository(b.db, b.rec).IzmijeniDnevnik(ctxRaz, j2.ID, func(*models.Journal) error { return nil }); err == nil {
		t.Error("IzmijeniDnevnik na zatvorenoj bazi prošlo je bez greške")
	}
	if err := NewJournalRepository(b.db, b.rec).SaveJournal(ctxRaz, j2); err == nil {
		t.Error("SaveJournal na zatvorenoj bazi prošao je bez greške")
	}
}

func TestDnevnikCOPVerzijaNaPovrsini(t *testing.T) {
	sNedovrsenima(t)
	predlozak := noviCvor(t, "predlozak")
	a, b := kopijaCvora(t, predlozak, "ured"), kopijaCvora(t, predlozak, "teren")
	j := noviDnevnikCOP(t, a)
	uObaSmjera(t, a, b)
	od := time.Date(2026, 9, 20, 8, 0, 0, 0, models.Zagreb)
	izmijeniDnevnik(t, a, j.ID, preuzmiDezurnog("u-ana", "Ana Dežurna", od))
	izmijeniDnevnik(t, b, j.ID, izmijeniNaslovnicu("Dnevnik COP-a — 2", "dopuna", nil))
	uObaSmjera(t, a, b)

	v := verzijeOd(t, a, EntityJournals, j.ID)
	if len(v) != 3 {
		t.Fatalf("očekivano 3 verzije, ima %d", len(v))
	}
	// verzija s dežurnim (v[1]) i zadnja verzija (v[2]) ne smiju se obrisati
	provjeriOdbijenoPrikazano(t, "verzija s dežurnim", obrisiSProvjerom(t, a, v[1]))
	if !prikazanaVerzija(t, a, EntityJournals, j.ID, v[2]) {
		t.Error("zadnja verzija nije prikazana")
	}
	// arhivirana verzija ne ulazi u složeni živi dnevnik
	pov, err := a.rec.History(ctxRaz, EntityJournals, j.ID)
	nuzno(t, err)
	if dnevnikVerzijaVrijedi(pov, ledger.Version{VersionID: "arh-stara", Archived: true}) {
		t.Error("starija arhivirana verzija ne smije biti prikazana")
	}
	// kad je dnevnik ovjeren, vrijedi samo ovjerena verzija
	ovjera := time.Date(2026, 9, 22, 12, 0, 0, 0, time.UTC)
	izmijeniDnevnik(t, a, j.ID, func(x *models.Journal) {
		x.DezurniID, x.DezurniIme, x.DezurniOd = "", "", nil
		x.ZakljucioID, x.Zakljucio, x.ZakljucenoAt = "u-vod", "Pero Voditelj", &ovjera
	})
	if prikazanaVerzija(t, a, EntityJournals, j.ID, v[1]) {
		t.Error("stara neovjerena verzija na ovjerenom dnevniku ne smije biti prikazana")
	}
}

func TestDnevnikCOPExplainQueryPlan(t *testing.T) {
	c := noviCvor(t, "velika-cop")
	tx, err := c.db.BeginTx(ctxRaz, nil)
	nuzno(t, err)
	stmt, err := tx.PrepareContext(ctxRaz, `INSERT INTO record_versions
		(version_id, entity, entity_id, node_id, supersedes, archived, payload, created_at, schema_version, channel)
		VALUES (?, ?, ?, ?, ?, 0, ?, ?, 1, '')`)
	nuzno(t, err)
	dan := time.Date(2026, 6, 1, 0, 0, 0, 0, time.UTC)
	for i := range 50000 {
		ent, eid := EntityReadings, fmt.Sprintf("r-%d", i)
		if i < 200 {
			ent, eid = EntityJournals, fmt.Sprintf("j-%d", i%50)
		}
		_, err = stmt.ExecContext(ctxRaz, oznakaU(dan.Add(time.Duration(i)*time.Millisecond), i), ent, eid, "ured", "", `{"id":"`+eid+`"}`, dan)
		nuzno(t, err)
	}
	nuzno(t, stmt.Close())
	nuzno(t, tx.Commit())
	_, err = c.db.ExecContext(ctxRaz, `ANALYZE`)
	nuzno(t, err)

	for naziv, q := range map[string]struct {
		sql  string
		args []any
	}{
		"povijestTx": {
			`SELECT version_id, COALESCE(supersedes, ''), node_id, archived, payload, channel, schema_version
			 FROM record_versions WHERE entity = ? AND entity_id = ? ORDER BY version_id DESC`,
			[]any{EntityJournals, "j-1"},
		},
		"zadnjaVerzijaDijelaTx": {
			`SELECT archived, payload FROM record_versions WHERE entity = ? AND entity_id = ? ORDER BY version_id DESC LIMIT 1`,
			[]any{EntityJournals, "j-1"},
		},
		"sazimanjePrethodnice": {
			`SELECT supersedes FROM record_versions WHERE entity = ? AND supersedes <> ''`,
			[]any{EntityJournals},
		},
	} {
		rows, err := c.db.QueryContext(ctxRaz, `EXPLAIN QUERY PLAN `+q.sql, q.args...)
		nuzno(t, err)
		var plan []string
		for rows.Next() {
			var id, parent, notused int
			var detail string
			nuzno(t, rows.Scan(&id, &parent, &notused, &detail))
			plan = append(plan, detail)
		}
		nuzno(t, rows.Err())
		rows.Close()
		tekst := strings.Join(plan, "; ")
		if strings.Contains(tekst, "SCAN record_versions") || !strings.Contains(tekst, "SEARCH record_versions USING INDEX") {
			t.Errorf("%s ne koristi indeks nad record_versions: %s", naziv, tekst)
		}
	}
}

// Povijest sažeta starijim pravilom čuva zadnju verziju dnevnika i zadnju
// verziju svakog računala, ali ne i ono između. Predaja dežurstva kojoj
// prethodnice više nema ne smije zato vratiti nekoga tko je već otišao.
func TestDnevnikCOPPredajaBezPrethodniceNeVracaDezurnog(t *testing.T) {
	sNedovrsenima(t)
	predlozak := noviCvor(t, "predlozak")
	a, b := kopijaCvora(t, predlozak, "ured"), kopijaCvora(t, predlozak, "teren")
	j := noviDnevnikCOP(t, a)
	izmijeniDnevnik(t, a, j.ID, preuzmiDezurnog("u-ana", "Ana Dežurna", time.Date(2026, 9, 20, 8, 0, 0, 0, models.Zagreb)))
	uObaSmjera(t, a, b)
	izmijeniDnevnik(t, b, j.ID, izmijeniNaslovnicu("Dnevnik COP-a — 2", "dopuna", nil))
	izmijeniDnevnik(t, b, j.ID, predajDezurnog())
	uObaSmjera(t, a, b)

	sve, err := a.rec.History(ctxRaz, EntityJournals, j.ID)
	nuzno(t, err)
	if len(sve) != 4 {
		t.Fatalf("povijest ima %d verzija, očekivano 4", len(sve))
	}
	htio := "Dnevnik COP-a — 2|dopuna|-|||-"
	for _, c := range []*cvor{a, b} {
		_, err := c.db.ExecContext(ctxRaz, `DELETE FROM record_versions WHERE version_id IN (?, ?)`, sve[1].VersionID, sve[3].VersionID)
		nuzno(t, err)
		_, err = ponovnoPokretanje(t, c)
		nuzno(t, err)
		if got := opisDnevnika(t, c, j.ID); got != htio {
			t.Errorf("%s nakon obnove: %s, htio %s", c.ime, got, htio)
		}
	}
}
