package peers_test

import (
	"context"
	"testing"
	"time"

	"github.com/google/uuid"

	"gocop/internal/ledger"
	"gocop/internal/models"
	"gocop/internal/repository"
	"gocop/internal/sadrzaj"
)

// stanjeKanala su stvarni skupovi redaka površine, verzija u knjizi i
// dokumenata u spremištu za jedan kanal.
type stanjeKanala struct {
	povrsina map[string]bool // "tablica:id"
	verzije  map[string]bool // version_id
	dok      map[string]bool // otisak
}

func snimiStanjeKanala(t *testing.T, n *node, sp *sadrzaj.Spremiste, kanal string, upiti map[string]string) stanjeKanala {
	t.Helper()
	st := stanjeKanala{povrsina: map[string]bool{}, verzije: map[string]bool{}, dok: map[string]bool{}}
	for tablica, upit := range upiti {
		rows, err := n.db.Query(upit)
		if err != nil {
			t.Fatalf("čitanje %s: %v", tablica, err)
		}
		for rows.Next() {
			var id string
			if err := rows.Scan(&id); err != nil {
				rows.Close()
				t.Fatal(err)
			}
			st.povrsina[tablica+":"+id] = true
		}
		if err := rows.Close(); err != nil {
			t.Fatal(err)
		}
	}
	rows, err := n.db.Query(`SELECT version_id FROM record_versions WHERE channel = ?`, kanal)
	if err != nil {
		t.Fatal(err)
	}
	for rows.Next() {
		var vid string
		if err := rows.Scan(&vid); err != nil {
			rows.Close()
			t.Fatal(err)
		}
		st.verzije[vid] = true
	}
	if err := rows.Close(); err != nil {
		t.Fatal(err)
	}
	if sp != nil {
		for _, k := range []string{kanal} {
			b, err := sp.PregledKanala(ctxRub, k, func(context.Context, string, string, string) (bool, error) { return true, nil })
			if err != nil {
				t.Fatal(err)
			}
			for i := 0; i < b.Ostaje; i++ {
				st.dok[k+":"+string(rune('0'+i))] = true
			}
		}
	}
	return st
}

func provjeriPregledIStvarno(t *testing.T, n *node, sp *sadrzaj.Spremiste, kanal string, upiti map[string]string) {
	t.Helper()
	prije := snimiStanjeKanala(t, n, sp, kanal, upiti)
	pregled, err := n.svc.PregledBrisanja(ctxRub, kanal)
	if err != nil {
		t.Fatalf("%s pregled: %v", kanal, err)
	}
	obrisano, err := n.svc.PurgeChannel(ctxRub, kanal)
	if err != nil {
		t.Fatalf("%s brisanje: %v", kanal, err)
	}
	poslije := snimiStanjeKanala(t, n, sp, kanal, upiti)

	if pregled != obrisano {
		t.Errorf("%s: pregled %+v != obrisano %+v", kanal, pregled, obrisano)
	}

	var nestaloPov, ostaloPov, novoPov int
	for k := range prije.povrsina {
		if poslije.povrsina[k] {
			ostaloPov++
		} else {
			nestaloPov++
		}
	}
	for k := range poslije.povrsina {
		if !prije.povrsina[k] {
			novoPov++
		}
	}
	stvarnoObrisanoPov := len(prije.povrsina) - len(poslije.povrsina)
	stvarnoOstajePov := len(poslije.povrsina)

	var nestaloVer int
	for v := range prije.verzije {
		if !poslije.verzije[v] {
			nestaloVer++
		}
	}
	stvarnoOstajeVer := len(poslije.verzije)

	t.Logf("%s: pregled=%+v | povrsina prije=%d poslije=%d (nestalo=%d ostalo=%d novo=%d netoObrisano=%d) | verzije nestalo=%d ostaje=%d",
		kanal, pregled, len(prije.povrsina), len(poslije.povrsina), nestaloPov, ostaloPov, novoPov, stvarnoObrisanoPov, nestaloVer, stvarnoOstajeVer)

	if pregled.Verzija != nestaloVer || pregled.OstajeVerzija != stvarnoOstajeVer {
		t.Errorf("%s verzije: pregled=(obrisano=%d ostaje=%d), stvarno=(obrisano=%d ostaje=%d)",
			kanal, pregled.Verzija, pregled.OstajeVerzija, nestaloVer, stvarnoOstajeVer)
	}
	if sp != nil {
		stvarnoObrisanoDok := len(prije.dok) - len(poslije.dok)
		stvarnoOstajeDok := len(poslije.dok)
		if pregled.Dokumenata != stvarnoObrisanoDok || pregled.OstajeDokumenata != stvarnoOstajeDok {
			t.Errorf("%s dokumenti: pregled=(obrisano=%d ostaje=%d), stvarno=(obrisano=%d ostaje=%d)",
				kanal, pregled.Dokumenata, pregled.OstajeDokumenata, stvarnoObrisanoDok, stvarnoOstajeDok)
		}
	}
	if pregled.Zapisa != stvarnoObrisanoPov || pregled.OstajeZapisa != stvarnoOstajePov {
		t.Errorf("%s zapisi: pregled=(obrisano=%d ostaje=%d vracaSe=%d), stvarno=(prije=%d poslije=%d nestalo=%d ostalo=%d novo=%d)",
			kanal, pregled.Zapisa, pregled.OstajeZapisa, pregled.VracaSeZapisa,
			len(prije.povrsina), len(poslije.povrsina), nestaloPov, ostaloPov, novoPov)
	}
}

func TestPregledBrisanjaUsporedbaSaStvarnim(t *testing.T) {
	t.Run("ocitanja", func(t *testing.T) {
		laptop, ured := cvorSPovrsinom(t, "laptop-baranja"), cvorSPovrsinom(t, "cop-osijek")
		stID := uuid.New()
		sada := time.Date(2026, 5, 10, 7, 0, 0, 0, time.UTC)
		for _, n := range []*node{laptop, ured} {
			if _, err := n.db.Exec(`INSERT INTO stations (id, code, name, created_at, updated_at) VALUES (?, 'l-1', 'Letva 1', ?, ?)`,
				stID.String(), sada, sada); err != nil {
				t.Fatal(err)
			}
			if _, err := n.db.Exec(`INSERT INTO sections (code, sector_id, area_id, description, created_at, updated_at) VALUES ('D-16', 'B', 16, 'Dionica 16', ?, ?)`, sada, sada); err != nil {
				t.Fatal(err)
			}
			if _, err := n.db.Exec(`INSERT INTO section_stations (section_code, station_id, created_at) VALUES ('D-16', ?, ?)`, stID.String(), sada); err != nil {
				t.Fatal(err)
			}
		}
		kanal := ledger.ChannelFor(ledger.ChannelReadings, 16, 2026)
		rl := repository.NewReadingRepository(laptop.db, laptop.rec)
		ru := repository.NewReadingRepository(ured.db, ured.rec)
		cm := func(v int) *int { return &v }

		// 1) samo ured
		rUred := &models.Reading{ID: uuid.New(), StationID: stID.String(), MeasuredAt: sada, LevelCm: cm(100), Source: "RUČNO"}
		if err := ru.Create(ctxRub, rUred); err != nil {
			t.Fatal(err)
		}
		// 2) samo laptop
		rLap := &models.Reading{ID: uuid.New(), StationID: stID.String(), MeasuredAt: sada.Add(time.Hour), LevelCm: cm(110), Source: "RUČNO"}
		if err := rl.Create(ctxRub, rLap); err != nil {
			t.Fatal(err)
		}
		// 3) laptop pa ured izmijeni
		rIzm := &models.Reading{ID: uuid.New(), StationID: stID.String(), MeasuredAt: sada.Add(2 * time.Hour), LevelCm: cm(120), Source: "RUČNO"}
		if err := rl.Create(ctxRub, rIzm); err != nil {
			t.Fatal(err)
		}
		// 4) laptop upiše, ured obriše, ured ponovno upiše pod istom oznakom
		rPonovo := &models.Reading{ID: uuid.New(), StationID: stID.String(), MeasuredAt: sada.Add(3 * time.Hour), LevelCm: cm(130), Source: "RUČNO"}
		if err := rl.Create(ctxRub, rPonovo); err != nil {
			t.Fatal(err)
		}
		time.Sleep(3 * time.Millisecond)
		predaj(t, laptop, ured)
		rIzm.LevelCm = cm(125)
		if err := ru.Update(ctxRub, rIzm); err != nil {
			t.Fatal(err)
		}
		if err := ru.Delete(ctxRub, rPonovo.ID); err != nil {
			t.Fatal(err)
		}
		time.Sleep(3 * time.Millisecond)
		rPonovo.LevelCm = cm(135)
		if err := ru.Create(ctxRub, rPonovo); err != nil {
			t.Fatal(err)
		}
		time.Sleep(3 * time.Millisecond)
		predaj(t, ured, laptop)

		provjeriPregledIStvarno(t, laptop, nil, kanal, map[string]string{
			"readings":          `SELECT id FROM readings WHERE channel = '` + kanal + `'`,
			"odbacena_ocitanja": `SELECT id FROM odbacena_ocitanja`,
		})
	})

	t.Run("dnevnici", func(t *testing.T) {
		laptop, ured := cvorSPovrsinom(t, "laptop-baranja"), cvorSPovrsinom(t, "cop-osijek")
		kanal := kanalDnevnika
		rl := repository.NewJournalRepository(laptop.db, laptop.rec)
		ru := repository.NewJournalRepository(ured.db, ured.rec)
		dan := time.Date(2026, 5, 10, 0, 0, 0, 0, time.UTC)

		// 1) samo ured: dnevnik + list + upis
		jU := dnevnikBP16()
		upisiDnevnik(t, ured, &jU)
		if err := ru.SaveSheet(ctxRub, &models.JournalSheet{JournalID: jU.ID, Date: dan}); err != nil {
			t.Fatal(err)
		}
		if err := ru.SaveEntry(ctxRub, &models.JournalEntry{JournalID: jU.ID, Date: dan, Kind: models.EntryKindNote, Text: "ured", UserID: "u-1", UserName: "Ana"}); err != nil {
			t.Fatal(err)
		}
		// 2) dnevnik ureda s vlastitim upisom laptopa i tuđim listom
		jM := dnevnikBP16()
		jM.Title = "Mješoviti dnevnik"
		upisiDnevnik(t, ured, &jM)
		if err := ru.SaveSheet(ctxRub, &models.JournalSheet{JournalID: jM.ID, Date: dan}); err != nil {
			t.Fatal(err)
		}
		predaj(t, ured, laptop)
		if err := rl.SaveEntry(ctxRub, &models.JournalEntry{JournalID: jM.ID, Date: dan, Kind: models.EntryKindNote, Text: "laptop", UserID: "u-2", UserName: "Ivo"}); err != nil {
			t.Fatal(err)
		}
		// 3) upis na laptopu, ured ga obriše pa ured ponovno upiše pod istom oznakom
		ePonovo := &models.JournalEntry{JournalID: jM.ID, Date: dan.AddDate(0, 0, 1), Kind: models.EntryKindNote, Text: "stari laptop", UserID: "u-2", UserName: "Ivo"}
		if err := rl.SaveEntry(ctxRub, ePonovo); err != nil {
			t.Fatal(err)
		}
		time.Sleep(3 * time.Millisecond)
		predaj(t, laptop, ured)
		obrisiZapis(t, ured, kanal, repository.EntityJournalEntries, ePonovo.ID, ePonovo)
		ePonovo.Text = "novi ured"
		if err := ru.SaveEntry(ctxRub, ePonovo); err != nil {
			t.Fatal(err)
		}
		time.Sleep(3 * time.Millisecond)
		predaj(t, ured, laptop)

		provjeriPregledIStvarno(t, laptop, nil, kanal, map[string]string{
			"journals":           `SELECT id FROM journals WHERE channel = '` + kanal + `'`,
			"journal_sheets":     `SELECT id FROM journal_sheets`,
			"journal_entries":    `SELECT id FROM journal_entries`,
			"journal_izvornici":  `SELECT journal_id FROM journal_izvornici`,
			"dnevna_izvjesca":    `SELECT id FROM dnevna_izvjesca`,
			"dezurstva":          `SELECT id FROM dezurstva`,
			"sektorska_izvjesca": `SELECT id FROM sektorska_izvjesca`,
		})
	})

	t.Run("vodocuvarski-osnovno", func(t *testing.T) {
		laptop, ured := cvorSPovrsinom(t, "laptop-baranja"), cvorSPovrsinom(t, "cop-osijek")
		spL := otvoriSpremiste(t)
		laptop.svc.SetSpremiste(spL)
		prijasnje := repository.Spremiste()
		t.Cleanup(func() { repository.SetSpremiste(prijasnje) })
		repository.SetSpremiste(spL)
		kanal := ledger.ChannelFor(ledger.ChannelVodocuvar, 16, 2026)
		rl := repository.NewVodocuvarRepository(laptop.db, laptop.rec)
		ru := repository.NewVodocuvarRepository(ured.db, ured.rec)

		// 1) samo ured
		lU := &models.VodocuvarskiList{UserID: vodocuvarPero, Ime: "Pero", Sektor: "B", AreaID: 16, Datum: danObilaska, Opis: "ured"}
		if err := ru.Save(ctxRub, lU); err != nil {
			t.Fatal(err)
		}
		// 2) laptop pa ured izmijeni
		lM := listIve("laptop")
		if err := rl.Save(ctxRub, lM); err != nil {
			t.Fatal(err)
		}
		time.Sleep(3 * time.Millisecond)
		predaj(t, laptop, ured)
		lM.Zapazanja = "ured dodao"
		if err := ru.Save(ctxRub, lM); err != nil {
			t.Fatal(err)
		}
		time.Sleep(3 * time.Millisecond)
		predaj(t, ured, laptop)

		provjeriPregledIStvarno(t, laptop, spL, kanal, map[string]string{
			"vodocuvarski_listovi":   `SELECT id FROM vodocuvarski_listovi WHERE area_id = 16`,
			"vodocuvarski_izvornici": `SELECT list_id FROM vodocuvarski_izvornici`,
			"vodocuvarski_zadaci":    `SELECT id FROM vodocuvarski_zadaci WHERE area_id = 16`,
		})
	})

	t.Run("vodocuvarski-obrisano-ovdje-pa-ured", func(t *testing.T) {
		laptop, ured := cvorSPovrsinom(t, "laptop-baranja"), cvorSPovrsinom(t, "cop-osijek")
		kanal := ledger.ChannelFor(ledger.ChannelVodocuvar, 16, 2026)
		rl := repository.NewVodocuvarRepository(laptop.db, laptop.rec)
		ru := repository.NewVodocuvarRepository(ured.db, ured.rec)

		// laptop napiše pa obriše nacrt, a ured zatim upiše nov pod istom oznakom
		prvi := listIve("nacrt s laptopa")
		if err := rl.Save(ctxRub, prvi); err != nil {
			t.Fatal(err)
		}
		time.Sleep(3 * time.Millisecond)
		if err := rl.Delete(ctxRub, prvi.ID); err != nil {
			t.Fatal(err)
		}
		time.Sleep(3 * time.Millisecond)
		novi := listIve("novi iz ureda")
		if err := ru.Save(ctxRub, novi); err != nil {
			t.Fatal(err)
		}
		time.Sleep(3 * time.Millisecond)
		predaj(t, ured, laptop)

		provjeriPregledIStvarno(t, laptop, nil, kanal, map[string]string{
			"vodocuvarski_listovi":   `SELECT id FROM vodocuvarski_listovi WHERE area_id = 16`,
			"vodocuvarski_izvornici": `SELECT list_id FROM vodocuvarski_izvornici`,
			"vodocuvarski_zadaci":    `SELECT id FROM vodocuvarski_zadaci WHERE area_id = 16`,
		})
	})

	t.Run("vodocuvarski-djelomicni-spomenik", func(t *testing.T) {
		laptop, ured := cvorSPovrsinom(t, "laptop-baranja"), cvorSPovrsinom(t, "cop-osijek")
		kanal := ledger.ChannelFor(ledger.ChannelVodocuvar, 16, 2026)
		rl := repository.NewVodocuvarRepository(laptop.db, laptop.rec)
		ru := repository.NewVodocuvarRepository(ured.db, ured.rec)

		kad := time.Date(2026, 10, 14, 9, 0, 0, 0, time.UTC)
		l := listIve("obilazak nasipa")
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
		if err := ru.Delete(ctxRub, l.ID); err != nil {
			t.Fatal(err)
		}
		predaj(t, ured, laptop)

		provjeriPregledIStvarno(t, laptop, nil, kanal, map[string]string{
			"vodocuvarski_listovi":   `SELECT id FROM vodocuvarski_listovi WHERE area_id = 16`,
			"vodocuvarski_izvornici": `SELECT list_id FROM vodocuvarski_izvornici`,
			"vodocuvarski_zadaci":    `SELECT id FROM vodocuvarski_zadaci WHERE area_id = 16`,
		})
	})

	t.Run("vodocuvarski-ponovno-pisan", func(t *testing.T) {
		laptop, ured := cvorSPovrsinom(t, "laptop-baranja"), cvorSPovrsinom(t, "cop-osijek")
		kanal := ledger.ChannelFor(ledger.ChannelVodocuvar, 16, 2026)
		rl := repository.NewVodocuvarRepository(laptop.db, laptop.rec)
		ru := repository.NewVodocuvarRepository(ured.db, ured.rec)

		// laptop napiše nacrt, ured ga obriše pa ured napiše nov za isti dan (ista oznaka)
		prvi := listIve("stari s laptopa")
		if err := rl.Save(ctxRub, prvi); err != nil {
			t.Fatal(err)
		}
		time.Sleep(3 * time.Millisecond)
		predaj(t, laptop, ured)
		if err := ru.Delete(ctxRub, prvi.ID); err != nil {
			t.Fatal(err)
		}
		time.Sleep(3 * time.Millisecond)
		novi := listIve("novi iz ureda")
		if err := ru.Save(ctxRub, novi); err != nil {
			t.Fatal(err)
		}
		time.Sleep(3 * time.Millisecond)
		predaj(t, ured, laptop)

		provjeriPregledIStvarno(t, laptop, nil, kanal, map[string]string{
			"vodocuvarski_listovi":   `SELECT id FROM vodocuvarski_listovi WHERE area_id = 16`,
			"vodocuvarski_izvornici": `SELECT list_id FROM vodocuvarski_izvornici`,
			"vodocuvarski_zadaci":    `SELECT id FROM vodocuvarski_zadaci WHERE area_id = 16`,
		})
	})

	t.Run("vodocuvarski-dvojnik-s-pdf", func(t *testing.T) {
		laptop, ured := cvorSPovrsinom(t, "laptop-baranja"), cvorSPovrsinom(t, "cop-osijek")
		spL := otvoriSpremiste(t)
		laptop.svc.SetSpremiste(spL)
		prijasnje := repository.Spremiste()
		t.Cleanup(func() { repository.SetSpremiste(prijasnje) })
		repository.SetSpremiste(spL)
		kanal := ledger.ChannelFor(ledger.ChannelVodocuvar, 16, 2026)
		rl := repository.NewVodocuvarRepository(laptop.db, laptop.rec)
		ru := repository.NewVodocuvarRepository(ured.db, ured.rec)

		kad := time.Now().UTC()
		u := listIve("predan u uredu")
		u.PredanoAt = &kad
		if err := ru.Predaj(ctxRub, u, nil); err != nil {
			t.Fatal(err)
		}
		l := listIve("predan na laptopu")
		kasnije := kad.Add(time.Minute)
		l.PredanoAt = &kasnije
		if err := rl.Predaj(ctxRub, l, nil); err != nil {
			t.Fatal(err)
		}
		if err := rl.SaveIzvornik(ctxRub, &models.IzvornikLista{ListID: l.ID, PDF: []byte("%PDF laptop"), Sazetak: "s"}); err != nil {
			t.Fatal(err)
		}
		time.Sleep(3 * time.Millisecond)
		predaj(t, ured, laptop)

		provjeriPregledIStvarno(t, laptop, spL, kanal, map[string]string{
			"vodocuvarski_listovi":   `SELECT id FROM vodocuvarski_listovi WHERE area_id = 16`,
			"vodocuvarski_izvornici": `SELECT list_id FROM vodocuvarski_izvornici`,
			"vodocuvarski_zadaci":    `SELECT id FROM vodocuvarski_zadaci WHERE area_id = 16`,
		})
	})

	t.Run("prijave", func(t *testing.T) {
		laptop, ured := cvorSPovrsinom(t, "laptop-baranja"), cvorSPovrsinom(t, "cop-osijek")
		spL, spU := otvoriSpremiste(t), otvoriSpremiste(t)
		laptop.svc.SetSpremiste(spL)
		ured.svc.SetSpremiste(spU)
		prijasnje := repository.Spremiste()
		t.Cleanup(func() { repository.SetSpremiste(prijasnje) })
		kanal := ledger.ChannelFor(ledger.ChannelPrijave, 16, 2026)
		rl := repository.NewPrijavaRepository(laptop.db, laptop.rec)
		ru := repository.NewPrijavaRepository(ured.db, ured.rec)

		danP := time.Date(2026, 7, 1, 0, 0, 0, 0, time.UTC)
		repository.SetSpremiste(spU)
		pU := &models.PrijavaSTerena{UserID: "u-1", Ime: "Ana", Sektor: "B", AreaID: 16, Datum: danP, Vrsta: "kvar", Naslov: "Ured"}
		if err := ru.Save(ctxRub, pU); err != nil {
			t.Fatal(err)
		}
		repository.SetSpremiste(spL)
		pL := &models.PrijavaSTerena{UserID: "u-2", Ime: "Ivo", Sektor: "B", AreaID: 16, Datum: danP.AddDate(0, 0, 1), Vrsta: "kvar", Naslov: "Laptop"}
		if err := rl.Save(ctxRub, pL); err != nil {
			t.Fatal(err)
		}
		// laptop napiše prijavu, ured je obriše pa ponovno upiše pod istom oznakom
		pPonovo := &models.PrijavaSTerena{UserID: "u-2", Ime: "Ivo", Sektor: "B", AreaID: 16, Datum: danP.AddDate(0, 0, 2), Vrsta: "kvar", Naslov: "Stara laptop"}
		if err := rl.Save(ctxRub, pPonovo); err != nil {
			t.Fatal(err)
		}
		time.Sleep(3 * time.Millisecond)
		predaj(t, laptop, ured)
		if err := ru.Delete(ctxRub, pPonovo.ID); err != nil {
			t.Fatal(err)
		}
		time.Sleep(3 * time.Millisecond)
		pPonovo.UpdatedAt = time.Time{}
		pPonovo.Naslov = "Nova ured"
		if err := ru.Save(ctxRub, pPonovo); err != nil {
			t.Fatal(err)
		}
		time.Sleep(3 * time.Millisecond)
		predaj(t, ured, laptop)

		provjeriPregledIStvarno(t, laptop, spL, kanal, map[string]string{
			"prijave":           `SELECT id FROM prijave WHERE area_id = 16`,
			"prijave_izvornici": `SELECT prijava_id FROM prijave_izvornici`,
		})
	})
}
