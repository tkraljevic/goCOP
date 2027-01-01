package peers_test

import (
	"context"
	"testing"
	"time"

	"gocop/internal/ledger"
	"gocop/internal/models"
	"gocop/internal/peers"
	"gocop/internal/pretplate"
	"gocop/internal/repository"
	"gocop/internal/sadrzaj"
)

// Brisanje kanala zapisa koji je nastao na laptopu, a ured ga je poslije
// mijenjao ili obrisao. Tuđa izmjena odlazi s laptopa, a zapis ostaje
// onakav kakav je nastao ovdje, odmah i nakon ponovnog pokretanja
// programa. Osobe su izmišljene: Ivo Ivić je vodočuvar BP 16.

// laptopIUred diže ured, koji prati sve, i laptop koji prati vodočuvarski
// dnevnik BP 16, svakog sa svojim spremištem sadržaja
func laptopIUred(t *testing.T, ctx context.Context) (ured, laptop *node, spU, spL *sadrzaj.Spremiste, pravilo pretplate.Subscription) {
	t.Helper()
	ured = startNodeBezRegistra(t, ctx, "cop-osijek")
	laptop = startNodeBezRegistra(t, ctx, "laptop-baranja")
	founder(t, ctx, ured, "Hrvatske vode")
	pair(t, ctx, ured, laptop)
	prijasnje := repository.Spremiste()
	t.Cleanup(func() { repository.SetSpremiste(prijasnje) })
	spU, spL = otvoriSpremiste(t), otvoriSpremiste(t)
	ured.svc.SetSpremiste(spU)
	laptop.svc.SetSpremiste(spL)
	ured.svc.SetWantsAll(true)
	pravilo, err := pretplateNa(laptop).AddSubscription(ctx, pretplate.Subscription{Kind: ledger.ChannelVodocuvar, AreaID: 16, Razina: pretplate.RazinaSve})
	if err != nil {
		t.Fatal(err)
	}
	repository.SetSpremiste(spL)
	return ured, laptop, spU, spL, pravilo
}

// listIve je Ivin dnevni list za dan obilaska
func listIve(opis string) *models.VodocuvarskiList {
	return &models.VodocuvarskiList{UserID: vodocuvarBP16, Ime: "Ivo Ivić", Sektor: "B", AreaID: 16, Datum: danObilaska, Opis: opis}
}

// obrisiKanalNaLaptopu makne pravilo i obriše kanal, a pregled prije
// brisanja mora reći isto što brisanje učini
func obrisiKanalNaLaptopu(t *testing.T, ctx context.Context, laptop *node, pravilo pretplate.Subscription, kanal string) peers.Brisanje {
	t.Helper()
	if err := pretplateNa(laptop).RemoveSubscription(ctx, pravilo.ID); err != nil {
		t.Fatal(err)
	}
	pregled, err := laptop.svc.PregledBrisanja(ctx, kanal)
	if err != nil {
		t.Fatal(err)
	}
	obrisano, err := laptop.svc.PurgeChannel(ctx, kanal)
	if err != nil || obrisano != pregled {
		t.Fatalf("obrisano %+v, pregled %+v, %v", obrisano, pregled, err)
	}
	return obrisano
}

// ponovnoPokretanje obnovi površinu iz knjige kao program pri pokretanju
func ponovnoPokretanje(t *testing.T, ctx context.Context, n *node) {
	t.Helper()
	if _, err := repository.ReplaySurface(ctx, n.db, n.rec); err != nil {
		t.Fatal(err)
	}
	if _, err := repository.ObnoviPovrsinu(ctx, n.db, n.rec); err != nil {
		t.Fatal(err)
	}
}

// Ivin nacrt napisan na laptopu ured obriše, a laptop primi brisanje. Kad
// laptop zatim obriše kanal, nacrt se ne smije vratiti ni nakon ponovnog
// pokretanja, ni u ured kad ga Ivo na laptopu ponovno otvori. Do ispravka
// brisanje je odnijelo spomenik ureda, pa je nacrt u knjizi opet bio živ.
func TestBrisanjeKanalaNeVracaZapisKojiJeUredObrisao(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
	defer cancel()
	ured, laptop, _, _, pravilo := laptopIUred(t, ctx)
	kanal := ledger.ChannelFor(ledger.ChannelVodocuvar, 16, 2026)

	l := listIve("nacrt s laptopa")
	if err := repository.NewVodocuvarRepository(laptop.db, laptop.rec).Save(ctx, l); err != nil {
		t.Fatal(err)
	}
	razmijeni(t, ctx, laptop, ured)
	if err := repository.NewVodocuvarRepository(ured.db, ured.rec).Delete(ctx, l.ID); err != nil {
		t.Fatal(err)
	}
	razmijeni(t, ctx, laptop, ured)
	if imaListVodocuvara(t, ctx, laptop, vodocuvarBP16) {
		t.Fatal("brisanje iz ureda nije stiglo na laptop")
	}
	vlastitih := verzijaAutora(t, laptop, kanal, laptop.id)

	b := obrisiKanalNaLaptopu(t, ctx, laptop, pravilo, kanal)
	if b.Zapisa != 0 || b.Verzija == 0 || b.OstajeVerzija != vlastitih+1 {
		t.Errorf("brisanje %+v, vlastitih verzija prije %d", b, vlastitih)
	}
	ponovnoPokretanje(t, ctx, laptop)
	if imaListVodocuvara(t, ctx, laptop, vodocuvarBP16) {
		t.Fatal("nakon ponovnog pokretanja na laptopu se vratio nacrt koji je ured obrisao")
	}
	zadnja, err := laptop.rec.Latest(ctx, repository.EntityVodocuvarski, l.ID)
	if err != nil || !zadnja.Archived || zadnja.NodeID != laptop.id || zadnja.Channel != kanal {
		t.Fatalf("zadnja verzija nacrta na laptopu: %+v %v", zadnja, err)
	}

	razmijeni(t, ctx, laptop, ured)
	if imaListVodocuvara(t, ctx, ured, vodocuvarBP16) {
		t.Error("nacrt koji je ured obrisao vratio se u ured")
	}
	if verzijaAutora(t, laptop, kanal, ured.id) != 0 {
		t.Error("razmjena je vratila verzije ureda na laptop koji kanal ne prati")
	}
	if primljeno, poslano, err := laptop.svc.SyncWith(ctx, ured.id); err != nil || primljeno != 0 || poslano != 0 {
		t.Errorf("ponovljena razmjena: primljeno %d, poslano %d, %v", primljeno, poslano, err)
	}
}

// Isti Ivin list predan je u uredu i, kasnije, bez veze na laptopu. Na
// laptopu tada stoje dva lista: uredov pod oznakom lista, a laptopov kao
// dvojnik. Brisanje kanala odnese uredov list, a laptopov ostaje, odmah i
// nakon ponovnog pokretanja. Do ispravka brisanje je odnijelo laptopov
// list, a uredov ostavilo kao nastao ovdje.
func TestBrisanjeKanalaOstavljaDvojnikNastaoNaLaptopu(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
	defer cancel()
	ured, laptop, _, _, pravilo := laptopIUred(t, ctx)
	kanal := ledger.ChannelFor(ledger.ChannelVodocuvar, 16, 2026)

	u := listIve("predan u uredu")
	kad := time.Now().UTC()
	u.PredanoAt = &kad
	if err := repository.NewVodocuvarRepository(ured.db, ured.rec).Predaj(ctx, u, nil); err != nil {
		t.Fatal(err)
	}
	l := listIve("predan na laptopu")
	kasnije := kad.Add(time.Minute)
	l.PredanoAt = &kasnije
	if err := repository.NewVodocuvarRepository(laptop.db, laptop.rec).Predaj(ctx, l, nil); err != nil {
		t.Fatal(err)
	}
	razmijeni(t, ctx, laptop, ured)
	if opisi := opisiListovaIve(t, ctx, laptop); len(opisi) != 2 {
		t.Fatalf("laptop ima listove %v, očekivana dva", opisi)
	}

	b := obrisiKanalNaLaptopu(t, ctx, laptop, pravilo, kanal)
	if b.Zapisa != 1 || b.OstajeZapisa != 1 {
		t.Errorf("brisanje %+v: očekivan jedan obrisan i jedan preostali list", b)
	}
	if opisi := opisiListovaIve(t, ctx, laptop); len(opisi) != 1 || opisi[0] != "predan na laptopu" {
		t.Fatalf("nakon brisanja na laptopu su listovi %v, očekivan samo predan na laptopu", opisi)
	}
	ponovnoPokretanje(t, ctx, laptop)
	if opisi := opisiListovaIve(t, ctx, laptop); len(opisi) != 1 || opisi[0] != "predan na laptopu" {
		t.Fatalf("nakon ponovnog pokretanja na laptopu su listovi %v", opisi)
	}
	razmijeni(t, ctx, laptop, ured)
	if opisi := opisiListovaIve(t, ctx, ured); len(opisi) != 2 {
		t.Errorf("u uredu su nakon brisanja na laptopu listovi %v, očekivana oba", opisi)
	}
}

// opisiListovaIve su opisi svih Ivinih listova za dan obilaska na čvoru
func opisiListovaIve(t *testing.T, ctx context.Context, n *node) []string {
	t.Helper()
	listovi, err := repository.NewVodocuvarRepository(n.db, n.rec).ListoviDana(ctx, vodocuvarBP16, danObilaska)
	if err != nil {
		t.Fatal(err)
	}
	var out []string
	for _, x := range listovi {
		out = append(out, x.Opis)
	}
	return out
}

// Ivo preda list na laptopu s PDF-om, a u uredu se izvornik zamijeni PDF-om
// ovjere. Brisanje kanala na laptopu odnese ovjeru iz ureda, a list s
// laptopa ostaje sa svojim PDF-om. Do ispravka je opis izvornika ostao i
// pokazivao na PDF ureda, koji je brisanje obrisalo.
func TestBrisanjeKanalaVracaIzvornikNastaoNaLaptopu(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
	defer cancel()
	ured, laptop, spU, spL, pravilo := laptopIUred(t, ctx)
	kanal := ledger.ChannelFor(ledger.ChannelVodocuvar, 16, 2026)

	l := listIve("predan na laptopu")
	kad := time.Now().UTC()
	l.PredanoAt = &kad
	rl := repository.NewVodocuvarRepository(laptop.db, laptop.rec)
	if err := rl.Predaj(ctx, l, nil); err != nil {
		t.Fatal(err)
	}
	pdfLaptopa, pdfUreda := []byte("%PDF list s laptopa"), []byte("%PDF ovjeren u uredu")
	if err := rl.SaveIzvornik(ctx, &models.IzvornikLista{ListID: l.ID, PDF: pdfLaptopa, Sazetak: "s"}); err != nil {
		t.Fatal(err)
	}
	repository.SetSpremiste(spU)
	razmijeni(t, ctx, laptop, ured)
	if err := repository.NewVodocuvarRepository(ured.db, ured.rec).SaveIzvornik(ctx, &models.IzvornikLista{ListID: l.ID, PDF: pdfUreda, Sazetak: "s"}); err != nil {
		t.Fatal(err)
	}
	repository.SetSpremiste(spL)
	razmijeni(t, ctx, laptop, ured)
	if iz, err := rl.GetIzvornik(ctx, l.ID); err != nil || iz == nil || string(iz.PDF) != string(pdfUreda) {
		t.Fatalf("ovjera iz ureda nije stigla na laptop: %+v %v", iz, err)
	}

	b := obrisiKanalNaLaptopu(t, ctx, laptop, pravilo, kanal)
	if b.Dokumenata != 1 || b.OstajeDokumenata != 1 {
		t.Errorf("brisanje %+v: očekivan jedan obrisan i jedan preostali dokument", b)
	}
	iz, err := rl.GetIzvornik(ctx, l.ID)
	if err != nil || iz == nil || string(iz.PDF) != string(pdfLaptopa) {
		t.Fatalf("nakon brisanja izvornik lista s laptopa je %+v, %v", iz, err)
	}
	if spL.Ima(ctx, sadrzaj.Otisak(pdfUreda)) {
		t.Error("PDF ovjere iz ureda ostao je na laptopu")
	}
	ponovnoPokretanje(t, ctx, laptop)
	if iz, err := rl.GetIzvornik(ctx, l.ID); err != nil || iz == nil || string(iz.PDF) != string(pdfLaptopa) {
		t.Fatalf("nakon ponovnog pokretanja izvornik je %+v, %v", iz, err)
	}
}

// Ivin nacrt s laptopa ured obriše, laptop makne praćenje, a ured zatim
// napiše Ivin list za isti dan, pod istom oznakom. Brisanje kanala na
// laptopu ponovi brisanje ureda vlastitim spomenikom, ali taj spomenik ne
// smije obrisati novi list u uredu, ni nakon razmjene. Kad laptop opet
// prati područje, dobije novi list. Do ispravka je spomenik nosio vrijeme
// brisanja, pa je bio noviji od lista ureda i obrisao ga.
func TestBrisanjeKanalaNeBriseNoviListUreda(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
	defer cancel()
	ured, laptop, _, _, pravilo := laptopIUred(t, ctx)
	kanal := ledger.ChannelFor(ledger.ChannelVodocuvar, 16, 2026)
	ru := repository.NewVodocuvarRepository(ured.db, ured.rec)

	l := listIve("nacrt s laptopa")
	if err := repository.NewVodocuvarRepository(laptop.db, laptop.rec).Save(ctx, l); err != nil {
		t.Fatal(err)
	}
	razmijeni(t, ctx, laptop, ured)
	if err := ru.Delete(ctx, l.ID); err != nil {
		t.Fatal(err)
	}
	razmijeni(t, ctx, laptop, ured)
	if err := pretplateNa(laptop).RemoveSubscription(ctx, pravilo.ID); err != nil {
		t.Fatal(err)
	}
	nov := listIve("novi list u uredu")
	if err := ru.Save(ctx, nov); err != nil || nov.ID != l.ID {
		t.Fatalf("novi list u uredu: %s (nacrt %s), %v", nov.ID, l.ID, err)
	}
	razmijeni(t, ctx, laptop, ured)

	if _, err := laptop.svc.PurgeChannel(ctx, kanal); err != nil {
		t.Fatal(err)
	}
	razmijeni(t, ctx, laptop, ured)
	if opisi := opisiListovaIve(t, ctx, ured); len(opisi) != 1 || opisi[0] != "novi list u uredu" {
		t.Fatalf("u uredu su nakon brisanja na laptopu listovi %v", opisi)
	}
	if imaListVodocuvara(t, ctx, laptop, vodocuvarBP16) {
		t.Error("na laptopu je ostao list koji ne prati")
	}

	if _, err := pretplateNa(laptop).AddSubscription(ctx, pretplate.Subscription{Kind: ledger.ChannelVodocuvar, AreaID: 16, Razina: pretplate.RazinaSve}); err != nil {
		t.Fatal(err)
	}
	razmijeni(t, ctx, laptop, ured)
	if opisi := opisiListovaIve(t, ctx, laptop); len(opisi) != 1 || opisi[0] != "novi list u uredu" {
		t.Errorf("laptop koji opet prati područje ima listove %v", opisi)
	}
}

// Zadatak koji je ured zadao Ivi, a Ivo ga još nije zatvorio, nema list.
// Brisanje kanala ga odnese s laptopa, pregled ga broji, a ponovno
// pokretanje ga ne vraća. Do ispravka je ostajao na laptopu bez ijedne
// verzije u knjizi.
func TestBrisanjeKanalaOdnosiOtvoreniZadatak(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
	defer cancel()
	ured, laptop, _, _, pravilo := laptopIUred(t, ctx)
	kanal := ledger.ChannelFor(ledger.ChannelVodocuvar, 16, 2026)
	z := &models.Zadatak{UserID: vodocuvarBP16, Sektor: "B", AreaID: 16, Tekst: "obići nasip Draž", ZadanoAt: danObilaska, Za: danObilaska, Status: models.ZadatakOtvoren}
	if err := repository.NewVodocuvarRepository(ured.db, ured.rec).SaveZadatak(ctx, z); err != nil {
		t.Fatal(err)
	}
	razmijeni(t, ctx, laptop, ured)
	zadataka := func() int {
		var n int
		if err := laptop.db.QueryRow(`SELECT count(*) FROM vodocuvarski_zadaci WHERE id = ?`, z.ID).Scan(&n); err != nil {
			t.Fatal(err)
		}
		return n
	}
	if zadataka() != 1 {
		t.Fatal("zadatak iz ureda nije stigao na laptop")
	}

	if b := obrisiKanalNaLaptopu(t, ctx, laptop, pravilo, kanal); b.Zapisa != 1 {
		t.Errorf("brisanje %+v: očekivan jedan obrisan zadatak", b)
	}
	if zadataka() != 0 {
		t.Fatal("otvoreni zadatak ureda ostao je na laptopu")
	}
	ponovnoPokretanje(t, ctx, laptop)
	if zadataka() != 0 {
		t.Error("ponovno pokretanje vratilo je zadatak")
	}
}

// Ivin list predan je u uredu bez PDF-a, a kasnije na laptopu s PDF-om, pa
// je list s laptopa dvojnik. Nakon brisanja kanala list s laptopa odmah ima
// svoj PDF, a ne tek nakon ponovnog pokretanja.
func TestBrisanjeKanalaVracaPDFDvojnikaNastalogNaLaptopu(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
	defer cancel()
	ured, laptop, _, _, pravilo := laptopIUred(t, ctx)
	kanal := ledger.ChannelFor(ledger.ChannelVodocuvar, 16, 2026)

	u := listIve("predan u uredu")
	kad := time.Now().UTC()
	u.PredanoAt = &kad
	if err := repository.NewVodocuvarRepository(ured.db, ured.rec).Predaj(ctx, u, nil); err != nil {
		t.Fatal(err)
	}
	l := listIve("predan na laptopu")
	kasnije := kad.Add(time.Minute)
	l.PredanoAt = &kasnije
	rl := repository.NewVodocuvarRepository(laptop.db, laptop.rec)
	if err := rl.Predaj(ctx, l, nil); err != nil {
		t.Fatal(err)
	}
	pdf := []byte("%PDF list s laptopa")
	if err := rl.SaveIzvornik(ctx, &models.IzvornikLista{ListID: l.ID, PDF: pdf, Sazetak: "s"}); err != nil {
		t.Fatal(err)
	}
	razmijeni(t, ctx, laptop, ured)
	if opisi := opisiListovaIve(t, ctx, laptop); len(opisi) != 2 {
		t.Fatalf("laptop ima listove %v, očekivana dva", opisi)
	}

	obrisiKanalNaLaptopu(t, ctx, laptop, pravilo, kanal)
	listovi, err := rl.ListoviDana(ctx, vodocuvarBP16, danObilaska)
	if err != nil || len(listovi) != 1 || listovi[0].Opis != "predan na laptopu" {
		t.Fatalf("nakon brisanja listovi %+v, %v", listovi, err)
	}
	if iz, err := rl.GetIzvornik(ctx, listovi[0].ID); err != nil || iz == nil || string(iz.PDF) != string(pdf) {
		t.Errorf("nakon brisanja list s laptopa ima izvornik %+v, %v", iz, err)
	}
}

// Perin list s fotografijom stigao je iz ureda, a rukovoditelj je na
// laptopu upisao zapažanje. List ostaje jer je mijenjan ovdje, a s njim i
// fotografija. Do ispravka je fotografija obrisana, a list je na nju i
// dalje pokazivao.
func TestBrisanjeKanalaOstavljaFotografijuListaMijenjanogNaLaptopu(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
	defer cancel()
	ured, laptop, spU, spL, pravilo := laptopIUred(t, ctx)
	kanal := ledger.ChannelFor(ledger.ChannelVodocuvar, 16, 2026)
	foto := listSFotografijomZa(t, ctx, ured, spU, vodocuvarPero, "Pero Perić", "foto-pero")
	repository.SetSpremiste(spL)
	razmijeni(t, ctx, laptop, ured)
	if fotografijaNaCvoru(t, ctx, laptop, spL, "foto-pero") != string(foto) {
		t.Fatal("fotografija nije stigla na laptop")
	}
	rl := repository.NewVodocuvarRepository(laptop.db, laptop.rec)
	l, err := rl.ZaDan(ctx, vodocuvarPero, danObilaska)
	if err != nil || l == nil {
		t.Fatalf("Perin list na laptopu: %v", err)
	}
	l.Zapazanja = "rukovoditelj: nasip pregledan"
	if err := rl.Save(ctx, l); err != nil {
		t.Fatal(err)
	}

	if b := obrisiKanalNaLaptopu(t, ctx, laptop, pravilo, kanal); b.Dokumenata != 0 || b.OstajeDokumenata != 1 {
		t.Errorf("brisanje %+v: fotografija lista koji ostaje mora ostati", b)
	}
	if fotografijaNaCvoru(t, ctx, laptop, spL, "foto-pero") != string(foto) {
		t.Error("fotografija lista koji je ostao na laptopu obrisana je")
	}
}

// Ivin nacrt s laptopa ured obriše, pa se za isti dan ponovno napiše nov
// nacrt (bilo u uredu, bilo na laptopu) prije nego što laptop makne
// praćenje i obriše kanal. Stari obrisani nacrt i njegove bilješke ne smiju
// se vratiti ni na laptop ni u ured, a noviji list ureda ni noviji nacrt
// napisan na laptopu ne smiju biti obrisani.
func TestBrisanjeKanalaNeVracaObrisanPaPonovnoPisanNacrt(t *testing.T) {
	t.Run("ured obriše pa napiše nov nacrt", func(t *testing.T) {
		ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
		defer cancel()
		ured, laptop, _, spL, pravilo := laptopIUred(t, ctx)
		kanal := ledger.ChannelFor(ledger.ChannelVodocuvar, 16, 2026)
		rl := repository.NewVodocuvarRepository(laptop.db, laptop.rec)
		ru := repository.NewVodocuvarRepository(ured.db, ured.rec)

		// Nacrt na laptopu s bilješkom i fotografijom
		prvi := listIve("stari nacrt s laptopa")
		t1 := time.Date(2026, time.May, 10, 8, 0, 0, 0, time.UTC)
		prvi.NapisanoAt = &t1
		prvi.Upisi = []models.UpisRukovoditelja{{UserID: "ruk-1", Ime: "Ana Anić", Kad: t1, Tekst: "stara bilješka"}}
		foto := []byte("JPEG-stari-nacrt-ive")
		otisak, err := spL.Upisi(ctx, "image/jpeg", foto, "", sadrzaj.Veza{
			Entitet: repository.EntityVodocuvarski, EntitetID: models.IDListaVodocuvara(vodocuvarBP16, danObilaska),
			Uloga: "prilog:foto-stari", Kanal: kanal,
		})
		if err != nil {
			t.Fatal(err)
		}
		prvi.Prilozi = []models.PrilogLista{{ID: "foto-stari", Naziv: "stari.jpg", Vrsta: "image/jpeg", Bajtova: len(foto), Sadrzaj: otisak}}
		if err := rl.Save(ctx, prvi); err != nil {
			t.Fatal(err)
		}
		razmijeni(t, ctx, laptop, ured)

		// Ured obriše nacrt i zatim za isti dan upiše nov list
		if err := ru.Delete(ctx, prvi.ID); err != nil {
			t.Fatal(err)
		}
		t2 := t1.Add(time.Hour)
		novi := listIve("novi nacrt ureda")
		novi.NapisanoAt = &t2
		if err := ru.Save(ctx, novi); err != nil || novi.ID != prvi.ID {
			t.Fatalf("novi nacrt ureda: %+v %v", novi, err)
		}
		razmijeni(t, ctx, laptop, ured)
		if opisi := opisiListovaIve(t, ctx, laptop); len(opisi) != 1 || opisi[0] != "novi nacrt ureda" {
			t.Fatalf("laptop prije brisanja ima %v", opisi)
		}

		// Laptop makne praćenje i obriše kanal: pregled i brisanje se moraju slagati
		obrisiKanalNaLaptopu(t, ctx, laptop, pravilo, kanal)
		if imaListVodocuvara(t, ctx, laptop, vodocuvarBP16) {
			t.Fatalf("obrisani nacrt vratio se na laptop: %v", opisiListovaIve(t, ctx, laptop))
		}
		ponovnoPokretanje(t, ctx, laptop)
		if imaListVodocuvara(t, ctx, laptop, vodocuvarBP16) {
			t.Fatalf("nakon ponovnog pokretanja obrisani nacrt vratio se na laptop: %v", opisiListovaIve(t, ctx, laptop))
		}

		// Razmjena ne smije obrisati noviji list ureda
		razmijeni(t, ctx, laptop, ured)
		if opisi := opisiListovaIve(t, ctx, ured); len(opisi) != 1 || opisi[0] != "novi nacrt ureda" {
			t.Fatalf("u uredu su nakon razmjene listovi %v", opisi)
		}

		// Ponovna pretplata, razmjena pa opet brisanje ne umnožava spomenike ni ne vraća stari nacrt
		pravilo2, err := pretplateNa(laptop).AddSubscription(ctx, pretplate.Subscription{Kind: ledger.ChannelVodocuvar, AreaID: 16, Razina: pretplate.RazinaSve})
		if err != nil {
			t.Fatal(err)
		}
		razmijeni(t, ctx, laptop, ured)
		vlastitihPrije := verzijaAutora(t, laptop, kanal, laptop.id)
		b2 := obrisiKanalNaLaptopu(t, ctx, laptop, pravilo2, kanal)
		if b2.OstajeVerzija != vlastitihPrije {
			t.Errorf("drugo brisanje dodalo je suvišan spomenik: prije %d, ostaje %d", vlastitihPrije, b2.OstajeVerzija)
		}
		if imaListVodocuvara(t, ctx, laptop, vodocuvarBP16) {
			t.Fatalf("nakon drugog brisanja vratio se stari nacrt: %v", opisiListovaIve(t, ctx, laptop))
		}
	})

	t.Run("ured obriše pa laptop napiše nov nacrt", func(t *testing.T) {
		ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
		defer cancel()
		ured, laptop, _, _, pravilo := laptopIUred(t, ctx)
		kanal := ledger.ChannelFor(ledger.ChannelVodocuvar, 16, 2026)
		rl := repository.NewVodocuvarRepository(laptop.db, laptop.rec)
		ru := repository.NewVodocuvarRepository(ured.db, ured.rec)

		// Nacrt na laptopu s bilješkom koju ured zatim obriše
		prvi := listIve("stari nacrt s laptopa")
		t1 := time.Date(2026, time.May, 10, 8, 0, 0, 0, time.UTC)
		prvi.NapisanoAt = &t1
		prvi.Upisi = []models.UpisRukovoditelja{{UserID: "ruk-1", Ime: "Ana Anić", Kad: t1, Tekst: "obrisana bilješka"}}
		if err := rl.Save(ctx, prvi); err != nil {
			t.Fatal(err)
		}
		razmijeni(t, ctx, laptop, ured)
		if err := ru.Delete(ctx, prvi.ID); err != nil {
			t.Fatal(err)
		}
		razmijeni(t, ctx, laptop, ured)

		// Na laptopu nastane nov nacrt za isti dan (s novom bilješkom, bez stare)
		t2 := t1.Add(time.Hour)
		novi := listIve("novi nacrt s laptopa")
		novi.NapisanoAt = &t2
		novi.Upisi = []models.UpisRukovoditelja{{UserID: "ruk-1", Ime: "Ana Anić", Kad: t2, Tekst: "nova bilješka"}}
		if err := rl.Save(ctx, novi); err != nil {
			t.Fatal(err)
		}

		obrisiKanalNaLaptopu(t, ctx, laptop, pravilo, kanal)
		ponovnoPokretanje(t, ctx, laptop)

		got, err := rl.ZaDan(ctx, vodocuvarBP16, danObilaska)
		if err != nil || got == nil {
			t.Fatalf("novi nacrt s laptopa nestao je nakon brisanja kanala: %+v %v", got, err)
		}
		if got.Opis != "novi nacrt s laptopa" || len(got.Upisi) != 1 || got.Upisi[0].Tekst != "nova bilješka" {
			t.Fatalf("nakon brisanja na laptopu je opis=%q upisi=%+v", got.Opis, got.Upisi)
		}
		razmijeni(t, ctx, laptop, ured)
		gotUred, err := ru.ZaDan(ctx, vodocuvarBP16, danObilaska)
		if err != nil || gotUred == nil || gotUred.Opis != "novi nacrt s laptopa" || len(gotUred.Upisi) != 1 || gotUred.Upisi[0].Tekst != "nova bilješka" {
			t.Fatalf("u uredu nakon razmjene: %+v %v", gotUred, err)
		}
	})
}

// Dežurstvo upisano na laptopu u dnevnik koji je ured obrisao ne smije se
// vratiti nakon brisanja kanala i ponovnog pokretanja; ako je siroto
// dežurstvo ostalo na površini, pregled i brisanje ga broje i uklanjaju.
// Dežurstvo uz živ (ili ovjeren) dnevnik ostaje na laptopu.
func TestBrisanjeKanalaNeVracaDezurstvoObrisanogDnevnika(t *testing.T) {
	pripremi := func(t *testing.T, ctx context.Context) (ured, laptop *node, pravilo pretplate.Subscription, kanal string) {
		t.Helper()
		ured, laptop, _, _, _ = laptopIUred(t, ctx)
		org := repository.NewOrgRepository(ured.db, ured.rec)
		if err := org.SaveSector(ctx, &models.Sector{ID: "B", Name: "Sektor B", VgoName: "VGO B", CenterCop: "COP B", Level: 2}); err != nil {
			t.Fatal(err)
		}
		if err := org.SaveArea(ctx, &models.Area{ID: 16, SectorID: "B", Name: "Područje 16", VgiName: "VGI 16"}); err != nil {
			t.Fatal(err)
		}
		pravilo, err := pretplateNa(laptop).AddSubscription(ctx, pretplate.Subscription{Kind: ledger.ChannelJournals, AreaID: 16, Razina: pretplate.RazinaSve})
		if err != nil {
			t.Fatal(err)
		}
		razmijeni(t, ctx, laptop, ured)
		return ured, laptop, pravilo, ledger.ChannelFor(ledger.ChannelJournals, 16, 2026)
	}
	brojDezur := func(t *testing.T, n *node, journalID string) int {
		t.Helper()
		var cnt int
		if err := n.db.QueryRow(`SELECT count(*) FROM dezurstva WHERE journal_id = ?`, journalID).Scan(&cnt); err != nil {
			t.Fatal(err)
		}
		return cnt
	}
	dan := time.Date(2026, time.May, 10, 7, 0, 0, 0, time.UTC)

	t.Run("ured obriše dnevnik dok laptop upiše dežurstvo", func(t *testing.T) {
		ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
		defer cancel()
		ured, laptop, pravilo, kanal := pripremi(t, ctx)
		ru := repository.NewJournalRepository(ured.db, ured.rec)
		rl := repository.NewJournalRepository(laptop.db, laptop.rec)

		j := models.Journal{AreaID: 16, Kind: models.JournalKindDefense, Title: "Dnevnik obrane BP 16", Year: 2026}
		if err := ru.SaveJournal(ctx, &j); err != nil {
			t.Fatal(err)
		}
		razmijeni(t, ctx, laptop, ured)

		dez := models.Dezurstvo{JournalID: j.ID, UserID: vodocuvarBP16, UserName: "Ivo Ivić", Od: dan, Do: dan.Add(12 * time.Hour)}
		if err := rl.SaveDezurstvo(ctx, &dez); err != nil {
			t.Fatal(err)
		}
		if _, err := ru.ArhivirajDnevnik(ctx, &j); err != nil {
			t.Fatal(err)
		}
		razmijeni(t, ctx, laptop, ured)

		obrisiKanalNaLaptopu(t, ctx, laptop, pravilo, kanal)
		ponovnoPokretanje(t, ctx, laptop)
		if n := brojDezur(t, laptop, j.ID); n != 0 {
			t.Fatalf("dežurstvo obrisanog dnevnika vratilo se u plan na laptopu (%d)", n)
		}
		// Razmjena nakon brisanja ne smije vratiti ni dežurstvo ni dnevnik
		razmijeni(t, ctx, laptop, ured)
		if n := brojDezur(t, ured, j.ID); n != 0 {
			t.Fatalf("dežurstvo se vratilo u ured (%d)", n)
		}
		// Ponovna pretplata, razmjena pa opet brisanje ne umnožava spomenike
		pravilo2, err := pretplateNa(laptop).AddSubscription(ctx, pretplate.Subscription{Kind: ledger.ChannelJournals, AreaID: 16, Razina: pretplate.RazinaSve})
		if err != nil {
			t.Fatal(err)
		}
		razmijeni(t, ctx, laptop, ured)
		vlastitihPrije := verzijaAutora(t, laptop, kanal, laptop.id)
		b2 := obrisiKanalNaLaptopu(t, ctx, laptop, pravilo2, kanal)
		if b2.OstajeVerzija != vlastitihPrije {
			t.Errorf("drugo brisanje dodalo je suvišan spomenik: prije %d, ostaje %d", vlastitihPrije, b2.OstajeVerzija)
		}
		ponovnoPokretanje(t, ctx, laptop)
		if n := brojDezur(t, laptop, j.ID); n != 0 {
			t.Fatalf("nakon drugog brisanja dežurstvo se vratilo (%d)", n)
		}
	})

	t.Run("siroto dežurstvo na površini pregled broji i brisanje uklanja", func(t *testing.T) {
		ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
		defer cancel()
		ured, laptop, pravilo, kanal := pripremi(t, ctx)
		ru := repository.NewJournalRepository(ured.db, ured.rec)
		rl := repository.NewJournalRepository(laptop.db, laptop.rec)

		j := models.Journal{AreaID: 16, Kind: models.JournalKindDefense, Title: "Dnevnik obrane BP 16", Year: 2026}
		if err := ru.SaveJournal(ctx, &j); err != nil {
			t.Fatal(err)
		}
		razmijeni(t, ctx, laptop, ured)

		dez := models.Dezurstvo{JournalID: j.ID, UserID: vodocuvarBP16, UserName: "Ivo Ivić", Od: dan, Do: dan.Add(12 * time.Hour)}
		if err := rl.SaveDezurstvo(ctx, &dez); err != nil {
			t.Fatal(err)
		}
		if _, err := ru.ArhivirajDnevnik(ctx, &j); err != nil {
			t.Fatal(err)
		}
		razmijeni(t, ctx, laptop, ured)

		// Simulacija baze nastale prije popravka primjene: dnevnik je obrisan,
		// ali je redak dežurstva ostao na površini bez svog dnevnika.
		if _, err := laptop.db.Exec(`INSERT OR IGNORE INTO dezurstva (id, journal_id, user_id, user_name, od, do_, created_at, updated_at)
			VALUES (?, ?, ?, 'Ivo Ivić', ?, ?, ?, ?)`, dez.ID, j.ID, vodocuvarBP16, dan, dan.Add(12*time.Hour), dan, dan); err != nil {
			t.Fatal(err)
		}

		b := obrisiKanalNaLaptopu(t, ctx, laptop, pravilo, kanal)
		if b.Zapisa != 1 || b.OstajeZapisa != 0 {
			t.Errorf("pregled/brisanje sirotog dežurstva: %+v, očekivano Zapisa=1 OstajeZapisa=0", b)
		}
		if n := brojDezur(t, laptop, j.ID); n != 0 {
			t.Fatalf("siroto dežurstvo ostalo je na površini (%d)", n)
		}
		ponovnoPokretanje(t, ctx, laptop)
		if n := brojDezur(t, laptop, j.ID); n != 0 {
			t.Fatalf("siroto dežurstvo vratilo se nakon ponovnog pokretanja (%d)", n)
		}
	})

	t.Run("živi dnevnik s vlastitim dežurstvom ostaje", func(t *testing.T) {
		ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
		defer cancel()
		ured, laptop, pravilo, kanal := pripremi(t, ctx)
		ru := repository.NewJournalRepository(ured.db, ured.rec)
		rl := repository.NewJournalRepository(laptop.db, laptop.rec)

		j := models.Journal{AreaID: 16, Kind: models.JournalKindDefense, Title: "Živi dnevnik BP 16", Year: 2026}
		if err := ru.SaveJournal(ctx, &j); err != nil {
			t.Fatal(err)
		}
		razmijeni(t, ctx, laptop, ured)

		dez := models.Dezurstvo{JournalID: j.ID, UserID: vodocuvarBP16, UserName: "Ivo Ivić", Od: dan, Do: dan.Add(12 * time.Hour)}
		if err := rl.SaveDezurstvo(ctx, &dez); err != nil {
			t.Fatal(err)
		}

		b := obrisiKanalNaLaptopu(t, ctx, laptop, pravilo, kanal)
		if b.Zapisa != 0 || b.OstajeZapisa != 2 {
			t.Errorf("živi dnevnik s vlastitim dežurstvom: %+v, očekivano Zapisa=0 OstajeZapisa=2", b)
		}
		ponovnoPokretanje(t, ctx, laptop)
		if n := brojDezur(t, laptop, j.ID); n != 1 {
			t.Fatalf("vlastito dežurstvo živog dnevnika nestalo je (%d)", n)
		}
	})

	t.Run("ovjeren dnevnik s tuđim brisanjem bez ovjere ostaje", func(t *testing.T) {
		ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
		defer cancel()
		ured, laptop, pravilo, kanal := pripremi(t, ctx)
		ru := repository.NewJournalRepository(ured.db, ured.rec)
		rl := repository.NewJournalRepository(laptop.db, laptop.rec)

		ovjera := dan.Add(24 * time.Hour)
		j := models.Journal{AreaID: 16, Kind: models.JournalKindDefense, Title: "Ovjeren dnevnik BP 16", Year: 2026}
		if err := ru.SaveJournal(ctx, &j); err != nil {
			t.Fatal(err)
		}
		j.ZakljucioID, j.Zakljucio, j.ZakljucenoAt = "r-1", "Ana Anić", &ovjera
		if err := ru.SaveJournal(ctx, &j); err != nil {
			t.Fatal(err)
		}
		razmijeni(t, ctx, laptop, ured)

		dez := models.Dezurstvo{JournalID: j.ID, UserID: vodocuvarBP16, UserName: "Ivo Ivić", Od: dan, Do: dan.Add(12 * time.Hour)}
		if err := rl.SaveDezurstvo(ctx, &dez); err != nil {
			t.Fatal(err)
		}
		// Treći čvor bez ovjere šalje brisanje neovjerenog dnevnika
		neovjeren := j
		neovjeren.ZakljucioID, neovjeren.Zakljucio, neovjeren.ZakljucenoAt = "", "", nil
		if _, err := ledger.New(laptop.db, "stari-laptop").ArchiveIn(ctx, laptop.db, kanal, repository.EntityJournals, j.ID, neovjeren); err != nil {
			t.Fatal(err)
		}

		b := obrisiKanalNaLaptopu(t, ctx, laptop, pravilo, kanal)
		if b.Zapisa != 0 || b.OstajeZapisa != 2 {
			t.Errorf("ovjeren dnevnik: %+v, očekivano Zapisa=0 OstajeZapisa=2", b)
		}
		ponovnoPokretanje(t, ctx, laptop)
		if n := brojDezur(t, laptop, j.ID); n != 1 {
			t.Fatalf("dežurstvo ovjerenog dnevnika nestalo je (%d)", n)
		}
	})
}
