package repository

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"

	"gocop/internal/ledger"
	"gocop/internal/models"
)

// Sažimanje knjige ne smije vratiti nacrt preko predanog lista ni izgubiti
// bilješku rukovoditelja, Odluke (8. 10. 2026.), pitanje 7: površina lista
// slaže se iz cijele povijesti, a sažimanje briše starije verzije. Osobe su
// izmišljene: vodočuvar Ivo Ivić, rukovoditeljica Ana Anić.

// ostariVerzije pomiče nastanak svih verzija na čvoru 200 dana unatrag, da ih
// sažimanje s rokom od 90 dana smije brisati
func ostariVerzije(t *testing.T, n *cvor) {
	t.Helper()
	_, err := n.db.Exec(`UPDATE record_versions SET created_at = ?`, time.Now().UTC().AddDate(0, 0, -200))
	nuzno(t, err)
}

// verzijeListaIve broji verzije lista Ive za 14. 10. u knjizi čvora
func verzijeListaIve(t *testing.T, n *cvor) int {
	t.Helper()
	var broj int
	nuzno(t, n.db.QueryRow(`SELECT count(*) FROM record_versions WHERE entity = ? AND entity_id = ?`,
		EntityVodocuvarski, models.IDListaVodocuvara(ivoIvic, danIve)).Scan(&broj))
	return broj
}

// Ivo preda list na laptopu, Ana na poslužitelju upiše bilješku na nacrt
// istog dana; nacrt je zadnja verzija. Poslužitelj sažme knjigu i površinu
// obnovi iz nje: list je i dalje predan, s Aninom bilješkom, a tako ga vidi
// i čvor koji se tek tada spoji i primi samo sažetu knjigu.
func TestSazimanjeNeVracaNacrtPrekoPredanogLista(t *testing.T) {
	a, b := noviCvor(t, "laptop"), noviCvor(t, "posluzitelj")
	predajIvu(t, a, "obilazak nasipa Batina")
	// laptop zatim piše i drugi list u istom kanalu, pa predan list nije
	// njegova zadnja verzija, koju sažimanje čuva zbog granice razmjene
	sutra := listIve("sutradan")
	sutra.Datum = danIve.AddDate(0, 0, 1)
	nuzno(t, NewVodocuvarRepository(a.db, a.rec).Save(ctxRaz, sutra))
	nacrtSUpisom(t, b, "pojačati noćnu ophodnju kod Batine", time.Date(2026, time.October, 14, 22, 0, 0, 0, models.Zagreb))
	posalji(t, a, b)
	ostariVerzije(t, b)

	if _, err := SazmiKnjigu(ctxRaz, b.db, b.rec, time.Now().AddDate(0, 0, -90)); err != nil {
		t.Fatal(err)
	}
	if n := verzijeListaIve(t, b); n != 1 {
		t.Errorf("nakon sažimanja lista ima %d verzija, očekivana samo zadnja", n)
	}
	if _, err := ReplaySurface(ctxRaz, b.db, b.rec); err != nil {
		t.Fatal(err)
	}
	l := jedanListIve(t, b)
	if !l.Predan() || l.Opis != "obilazak nasipa Batina" || !imaUpis(l, "pojačati noćnu ophodnju kod Batine") {
		t.Errorf("sažimanje je promijenilo list: %+v", l)
	}
	c := noviCvor(t, "novi")
	posalji(t, b, c)
	if l := jedanListIve(t, c); !l.Predan() || !imaUpis(l, "pojačati noćnu ophodnju kod Batine") {
		t.Errorf("čvor sa sažetom knjigom: %+v", l)
	}
	// list koji je već upisan kakav vrijedi ne upisuje se ponovno
	if n, err := NewVodocuvarRepository(b.db, b.rec).UpisiSlozeneListove(ctxRaz); err != nil || n != 0 {
		t.Errorf("ponovni upis: %d %v", n, err)
	}
}

// Nacrt obrisan na poslužitelju nakon što je list predan na laptopu: zadnja
// verzija je brisanje, a list vrijedi kao predan. Upisuje se kao nova
// verzija, pa ga sažimanje ne briše s brisanjem.
func TestSazimanjeNeBrisePredanListSBrisanjemNacrta(t *testing.T) {
	a, b := noviCvor(t, "laptop"), noviCvor(t, "posluzitelj")
	predajIvu(t, a, "obilazak nasipa")
	nacrt := listIve("nacrt na poslužitelju")
	repoB := NewVodocuvarRepository(b.db, b.rec)
	nuzno(t, repoB.Save(ctxRaz, nacrt))
	nuzno(t, repoB.Delete(ctxRaz, nacrt.ID))
	posalji(t, a, b)

	if n, err := repoB.UpisiSlozeneListove(ctxRaz); err != nil || n != 1 {
		t.Fatalf("upis lista kakav vrijedi: %d %v", n, err)
	}
	zadnja, err := b.rec.Latest(ctxRaz, EntityVodocuvarski, nacrt.ID)
	nuzno(t, err)
	if zadnja.Archived || !strings.Contains(string(zadnja.Payload), `"predano_at"`) {
		t.Errorf("zadnja verzija nije predan list: %s", zadnja.Payload)
	}
	if l := jedanListIve(t, b); !l.Predan() || l.Opis != "obilazak nasipa" {
		t.Errorf("površina nakon upisa: %+v", l)
	}
}

// List koji je pisao samo jedan čvor, i obrisan nacrt koji je zadnji, ne
// upisuju se; greška čitanja knjige zaustavlja upis i sažimanje.
func TestUpisSlozenihListovaGreske(t *testing.T) {
	a := noviCvor(t, "posluzitelj")
	repo := NewVodocuvarRepository(a.db, a.rec)
	nuzno(t, repo.Save(ctxRaz, listIve("samo ovdje")))
	upisi := func(id, cvor string, arhivirano int, payload string) {
		t.Helper()
		_, err := a.db.Exec(`INSERT INTO record_versions (version_id, entity, entity_id, node_id, supersedes, archived, payload, created_at, schema_version, channel)
			VALUES (?, ?, ?, ?, '', ?, ?, ?, 1, '')`, uuid.Must(uuid.NewV7()).String(), EntityVodocuvarski, id, cvor, arhivirano, payload, time.Now().UTC())
		nuzno(t, err)
	}
	// nacrt s dva čvora koji je zatim obrisan: na površini ga nema
	obrisan := models.IDListaVodocuvara(anaAnic, danIve)
	upisi(obrisan, "laptop", 0, `{"opis":"nacrt"}`)
	upisi(obrisan, "posluzitelj", 1, `{"opis":"nacrt"}`)
	if n, err := repo.UpisiSlozeneListove(ctxRaz); err != nil || n != 0 {
		t.Errorf("bez razlike nema upisa: %d %v", n, err)
	}

	prekinut, odustani := context.WithCancel(ctxRaz)
	odustani()
	if _, err := repo.UpisiSlozeneListove(prekinut); err == nil {
		t.Error("prekinut upis nije javio grešku")
	}

	osteceni := models.IDListaVodocuvara(ivoIvic, danIve.AddDate(0, 0, 3))
	upisi(osteceni, "laptop", 0, `{}`)
	upisi(osteceni, "posluzitelj", 0, `"nije list"`)
	prije := verzijeUKnjizi(t, a)
	if _, err := SazmiKnjigu(ctxRaz, a.db, a.rec, time.Now().Add(time.Hour)); err == nil || !strings.Contains(err.Error(), "prije sažimanja") {
		t.Errorf("oštećena verzija lista nije zaustavila sažimanje: %v", err)
	}
	if poslije := verzijeUKnjizi(t, a); poslije != prije {
		t.Errorf("knjiga je sažeta unatoč grešci: %d → %d verzija", prije, poslije)
	}
}

// verzijeUKnjizi broji sve verzije u knjizi čvora
func verzijeUKnjizi(t *testing.T, n *cvor) int {
	t.Helper()
	var broj int
	nuzno(t, n.db.QueryRow(`SELECT count(*) FROM record_versions`).Scan(&broj))
	return broj
}

// List koji je pisao samo jedan čvor: predan je dok je sat bio naprijed, a
// nacrt poslije njega ima raniju oznaku. Prije sažimanja upisuje se kakav
// vrijedi, s onim što stoji samo na ranijoj verziji.
func TestSazimanjeListaJednogCvoraSaSatomNaprijed(t *testing.T) {
	a := noviCvor(t, "laptop")
	repo := NewVodocuvarRepository(a.db, a.rec)
	predajIvu(t, a, "obilazak nasipa")
	id := models.IDListaVodocuvara(ivoIvic, danIve)
	predan, err := a.rec.Latest(ctxRaz, EntityVodocuvarski, id)
	nuzno(t, err)
	nacrt := *predan
	nacrt.VersionID, nacrt.Supersedes = oznakaU(time.Now().Add(time.Minute), 40), predan.VersionID
	nacrt.Payload = []byte(strings.Replace(string(sadrzajNacrta(t, predan.Payload)), "obilazak nasipa", "nacrt", 1))
	nuzno(t, primiPaket(t, a, nacrt))
	if n, err := repo.UpisiSlozeneListove(ctxRaz); err != nil || n != 1 {
		t.Fatalf("upisano %d, %v; očekivan 1 list", n, err)
	}
	if l := jedanListIve(t, a); !l.Predan() || l.Opis != "obilazak nasipa" {
		t.Errorf("list nakon upisa: %+v", l)
	}
}

// sadrzajNacrta je sadržaj predanog lista bez predaje
func sadrzajNacrta(t *testing.T, predan []byte) []byte {
	t.Helper()
	var l models.VodocuvarskiList
	nuzno(t, json.Unmarshal(predan, &l))
	l.PredanoAt = nil
	b, err := json.Marshal(l)
	nuzno(t, err)
	return b
}

// Najava kaže točno koliko će sažimanje obrisati i kad isti list pišu dva
// računala: list predan na oba ostaje cijel, a uz nacrt s drugog računala
// prije brisanja upiše se složen list. Najava sama ništa ne upiše.
func TestNajavaSazimanjaListova(t *testing.T) {
	rok := time.Now().AddDate(0, 0, -90)
	for ime, s := range map[string]struct {
		drugi func(b *cvor)
		treba []int // što briše prvo, drugo i treće sažimanje
	}{
		"predan na oba": {func(b *cvor) { predajIvu(t, b, "drugi obilazak") }, []int{0, 0, 0}},
		"predan i nacrt": {func(b *cvor) {
			nacrtSUpisom(t, b, "pojačati ophodnju", time.Date(2026, time.October, 14, 22, 0, 0, 0, models.Zagreb))
		}, []int{2, 0, 0}},
	} {
		a, b := noviCvor(t, "laptop"), noviCvor(t, "posluzitelj")
		predajIvu(t, a, "obilazak nasipa Batina")
		s.drugi(b)
		for i, n := range []*cvor{a, b} { // da list nije zadnja verzija nijednog računala
			l := listIve("drugi dan")
			l.Datum = danIve.AddDate(0, 0, i+1)
			nuzno(t, NewVodocuvarRepository(n.db, n.rec).Save(ctxRaz, l))
		}
		posalji(t, a, b)
		ostariVerzije(t, b)
		for i, treba := range s.treba {
			if ima := sazmiSNajavom(t, b, rok); ima != treba {
				t.Errorf("%s, %d. put: obrisano %d, a treba %d", ime, i+1, ima, treba)
			}
		}
	}
}

// Kad se podaci za najavu ne daju pročitati ili složen list upisati, broja
// nema
func TestNajavaSazimanjaGreskeBaze(t *testing.T) {
	for _, kvar := range []string{
		`DROP TABLE record_versions`,
		`ALTER TABLE record_versions RENAME COLUMN channel TO x`,
		`CREATE TRIGGER kvar BEFORE INSERT ON record_versions BEGIN SELECT RAISE(ABORT, 'kvar'); END`,
	} {
		a, b := noviCvor(t, "laptop"), noviCvor(t, "posluzitelj")
		predajIvu(t, a, "obilazak nasipa Batina")
		nacrtSUpisom(t, b, "pojačati ophodnju", time.Date(2026, time.October, 14, 22, 0, 0, 0, models.Zagreb))
		posalji(t, a, b)
		uBazi(t, b, kvar)
		if n, err := ZaSazimanje(ctxRaz, b.db, b.rec, time.Now()); err == nil {
			t.Errorf("%s: najavljeno %d bez greške", kvar, n)
		}
	}
	c := noviCvor(t, "laptop")
	nuzno(t, c.db.Close())
	if _, err := ZaSazimanje(ctxRaz, c.db, c.rec, time.Now()); err == nil {
		t.Error("zatvorena baza: nema greške")
	}
}

// Pokus sažimanja knjige dok istodobno stižu verzije s drugog računala:
// predani dnevni list vodočuvara i zadnja ispravna verzija zadatka ne smiju
// nestati iz knjige kad nacrt ili neispravna verzija stignu usred sažimanja.
func TestSazimanjeIIstodobniPrijem(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()

	const listova = 40
	const zadataka = 30
	davno := time.Now().UTC().AddDate(0, 0, -200)
	rok := time.Now().UTC().AddDate(0, 0, -90)

	srv := noviCvor(t, "posluzitelj")
	lap := noviCvor(t, "laptop")
	repoSrv := NewVodocuvarRepository(srv.db, srv.rec)

	// dodatni listovi s dvije verzije usporavaju pripremu da se sažimanje i
	// prijem doista preklope u stvarnom vremenu
	var pozadina []ledger.Version
	for i := range 250 {
		id := fmt.Sprintf("z-poz-%03d", i)
		z := models.Zadatak{ID: id, AreaID: 16, ZadanoAt: davno, UpdatedAt: davno}
		for range 2 {
			v := verzijaZa(t, EntityZadaci, id, noviVid(t), z)
			v.CreatedAt = davno
			pozadina = append(pozadina, v)
		}
	}
	samoUKnjigu(t, srv, pozadina)

	// 40 predanih listova i 30 ispravnih zadataka na poslužitelju
	listIDs := make([]string, listova)
	var paketi [][]ledger.Version
	for i := range listova {
		dan := danIve.AddDate(0, 0, i+10)
		kad := davno
		l := &models.VodocuvarskiList{
			UserID: ivoIvic, AreaID: 16, Datum: dan,
			Opis: fmt.Sprintf("predani obilazak %d", i), PredanoAt: &kad,
		}
		nuzno(t, repoSrv.Predaj(ctx, l, nil))
		listIDs[i] = l.ID
	}
	// još jedan noviji list na poslužitelju da predani listovi nisu zadnja
	// verzija autora u kanalu (granica razmjene)
	zadnji := &models.VodocuvarskiList{UserID: ivoIvic, AreaID: 16, Datum: danIve.AddDate(0, 0, listova+20), Opis: "noviji"}
	nuzno(t, repoSrv.Save(ctx, zadnji))
	ostariVerzije(t, srv)

	for i := range listova {
		dan := danIve.AddDate(0, 0, i+10)
		nacrt := &models.VodocuvarskiList{
			ID: listIDs[i], UserID: ivoIvic, AreaID: 16, Datum: dan,
			Opis: fmt.Sprintf("kasniji nacrt %d", i),
		}
		v := verzijaZa(t, EntityVodocuvarski, listIDs[i], noviVid(t), nacrt)
		v.NodeID = lap.ime
		v.Channel = listChannel(nacrt)
		v.CreatedAt = davno
		paketi = append(paketi, []ledger.Version{v})
	}

	zadatakIDs := make([]string, zadataka)
	for i := range zadataka {
		id := fmt.Sprintf("z-ispr-%03d", i)
		zadatakIDs[i] = id
		z := models.Zadatak{ID: id, AreaID: 16, ZadanoAt: davno, UpdatedAt: davno}
		v1 := verzijaZa(t, EntityZadaci, id, noviVid(t), z)
		v1.NodeID = srv.ime
		v1.CreatedAt = davno
		samoUKnjigu(t, srv, []ledger.Version{v1})

		v2 := verzijaZa(t, EntityZadaci, id, noviVid(t), z)
		v2.NodeID = lap.ime
		v2.CreatedAt = davno
		v2.Payload, _ = sNemogucimVremenima(t, v2.Payload)
		paketi = append(paketi, []ledger.Version{v2})
	}
	// noviji zadatak istog autora u zajedničkom kanalu da v1 nije na granici
	granicni := verzijaZa(t, EntityZadaci, "z-granica", noviVid(t), models.Zadatak{ID: "z-granica", ZadanoAt: davno, UpdatedAt: davno})
	granicni.NodeID = srv.ime
	granicni.CreatedAt = davno
	samoUKnjigu(t, srv, []ledger.Version{granicni})

	// istodobno: jedna gorutina prima verzije po jednu, druga sažima knjigu
	kreni := make(chan struct{})
	var wg sync.WaitGroup
	var errPrijem, errSazimanje error
	wg.Add(2)
	go func() {
		defer wg.Done()
		<-kreni
		for _, p := range paketi {
			if _, err := srv.rec.Apply(ctx, p); err != nil {
				errPrijem = err
				return
			}
			if err := ApplyVersions(ctx, srv.db, srv.rec, p); err != nil {
				errPrijem = err
				return
			}
		}
	}()
	go func() {
		defer wg.Done()
		<-kreni
		for range 8 {
			if _, err := SazmiKnjigu(ctx, srv.db, srv.rec, rok); err != nil {
				errSazimanje = err
				return
			}
		}
	}()
	close(kreni)
	wg.Wait()
	if errPrijem != nil {
		t.Fatalf("prijem: %v", errPrijem)
	}
	if errSazimanje != nil {
		t.Fatalf("sažimanje: %v", errSazimanje)
	}

	// nakon obnove površine iz knjige svaki predani list mora ostati predan,
	// a svaki zadatak s kasnijom neispravnom verzijom mora ostati na površini
	if _, err := ReplaySurface(ctx, srv.db, srv.rec); err != nil {
		t.Fatalf("ReplaySurface: %v", err)
	}
	izgubljenihListova := 0
	for _, id := range listIDs {
		l, err := repoSrv.Get(ctx, id)
		if err != nil || l == nil || !l.Predan() {
			if izgubljenihListova == 0 {
				var vcnt int
				nuzno(t, srv.db.QueryRow(`SELECT COUNT(*) FROM record_versions WHERE entity = ? AND entity_id = ?`, EntityVodocuvarski, id).Scan(&vcnt))
				t.Logf("prvi izgubljeni list %s: l=%+v err=%v verzija=%d", id, l, err, vcnt)
			}
			izgubljenihListova++
		}
	}
	if izgubljenihListova > 0 {
		t.Errorf("izgubljeno %d od %d predanih dnevnih listova nakon istodobnog sažimanja i prijema", izgubljenihListova, listova)
	}
	izgubljenihZadataka := 0
	for _, id := range zadatakIDs {
		var n int
		nuzno(t, srv.db.QueryRow(`SELECT COUNT(*) FROM vodocuvarski_zadaci WHERE id = ?`, id).Scan(&n))
		if n != 1 {
			izgubljenihZadataka++
		}
	}
	if izgubljenihZadataka > 0 {
		t.Errorf("izgubljeno %d od %d ispravnih zadataka nakon istodobnog sažimanja i prijema", izgubljenihZadataka, zadataka)
	}
}

// Kad brisanje u sažimanju padne ili je baza zatvorena, sažimanje javlja
// grešku, a pripremni upis složenog lista i sve verzije ostaju ispravni.
func TestSazmiKnjiguGreskeIPonistenje(t *testing.T) {
	a, b := noviCvor(t, "laptop"), noviCvor(t, "posluzitelj")
	predajIvu(t, a, "obilazak nasipa")
	nacrtSUpisom(t, b, "pojačati ophodnju", time.Date(2026, time.October, 14, 22, 0, 0, 0, models.Zagreb))
	posalji(t, a, b)
	ostariVerzije(t, b)
	prije := verzijeUKnjizi(t, b)
	uBazi(t, b, `CREATE TRIGGER odbij_sazimanje BEFORE DELETE ON record_versions BEGIN SELECT RAISE(ABORT, 'ne'); END`)
	if _, err := SazmiKnjigu(ctxRaz, b.db, b.rec, time.Now().AddDate(0, 0, -90)); err == nil {
		t.Fatal("sažimanje uz odbijeno brisanje nije javilo grešku")
	}
	// Upis složenog lista bio je u svojoj kratkoj transakciji prije brisanja,
	// pa je knjiga dobila složenu verziju, a nijedna verzija nije obrisana.
	if poslije := verzijeUKnjizi(t, b); poslije != prije+1 {
		t.Errorf("očekivano %d verzija (s upisanim složenim listom, bez brisanja), a ima %d", prije+1, poslije)
	}
	if _, err := ReplaySurface(ctxRaz, b.db, b.rec); err != nil {
		t.Fatalf("ReplaySurface nakon neuspjelog brisanja: %v", err)
	}
	if l := jedanListIve(t, b); !l.Predan() || !imaUpis(l, "pojačati ophodnju") {
		t.Errorf("list nakon neuspjelog brisanja nije ispravan: %+v", l)
	}
	// nečitljiva knjiga zaustavlja UpisiSlozeneListove i popisZaSazimanje
	uBazi(t, a, `DROP TABLE record_versions`)
	if _, err := NewVodocuvarRepository(a.db, a.rec).UpisiSlozeneListove(ctxRaz); err == nil {
		t.Error("UpisiSlozeneListove bez tablice nije javio grešku")
	}
	if _, err := popisZaSazimanje(ctxRaz, a.db, a.rec, time.Now()); err == nil {
		t.Error("popisZaSazimanje bez tablice nije javio grešku")
	}
	nuzno(t, b.db.Close())
	if _, err := SazmiKnjigu(ctxRaz, b.db, b.rec, time.Now()); err == nil {
		t.Error("SazmiKnjigu na zatvorenoj bazi nije javio grešku")
	}
	if _, err := popisZaSazimanje(ctxRaz, b.db, b.rec, time.Now()); err == nil {
		t.Error("popisZaSazimanje na zatvorenoj bazi nije javio grešku")
	}
}

// Istodobni prijem kasnijeg nacrta ni između upisa složenih listova i čitanja
// popisa za brisanje, ni između čitanja popisa i paketnog brisanja, ne može
// izgubiti predani dnevni list. Prekid paketnog brisanja na pola ostavlja
// ispravnu knjigu.
func TestSazimanjeNeGubiPredaniListIzmedjuKoraka(t *testing.T) {
	davno := time.Now().UTC().AddDate(0, 0, -200)
	rok := time.Now().UTC().AddDate(0, 0, -90)

	t.Run("prijem između upisa složenih listova i slaganja popisa", func(t *testing.T) {
		srv := noviCvor(t, "posluzitelj")
		repo := NewVodocuvarRepository(srv.db, srv.rec)
		predan := &models.VodocuvarskiList{UserID: ivoIvic, AreaID: 16, Datum: danIve, Opis: "predan obilazak", PredanoAt: &davno}
		nuzno(t, repo.Predaj(ctxRaz, predan, nil))
		sutra := &models.VodocuvarskiList{UserID: ivoIvic, AreaID: 16, Datum: danIve.AddDate(0, 0, 1), Opis: "drugi dan"}
		nuzno(t, repo.Save(ctxRaz, sutra))
		ostariVerzije(t, srv)

		// 1. korak: kratka transakcija upisa složenih listova završi.
		if n, err := repo.UpisiSlozeneListove(ctxRaz); err != nil || n != 0 {
			t.Fatalf("UpisiSlozeneListove: %d %v", n, err)
		}
		// Između 1. i 2. koraka stiže kasniji nacrt s laptopa preko predanog lista.
		nacrt := &models.VodocuvarskiList{ID: predan.ID, UserID: ivoIvic, AreaID: 16, Datum: danIve, Opis: "kasniji nacrt"}
		vNacrt := verzijaZa(t, EntityVodocuvarski, predan.ID, noviVid(t), nacrt)
		vNacrt.NodeID = "laptop"
		vNacrt.Channel = listChannel(nacrt)
		vNacrt.CreatedAt = davno
		nuzno(t, primiPaket(t, srv, vNacrt))

		// 2. i 3. korak: popis u čitanju mora sačuvati predani list jer mu je
		// stigao nacrt, pa brisanje ne smije obrisati predanu verziju.
		ids, err := popisZaSazimanje(ctxRaz, srv.db, srv.rec, rok)
		nuzno(t, err)
		if _, err := srv.rec.ObrisiVerzijeUPaketima(ctxRaz, ids); err != nil {
			t.Fatal(err)
		}
		if _, err := ReplaySurface(ctxRaz, srv.db, srv.rec); err != nil {
			t.Fatal(err)
		}
		got := jedanListIve(t, srv)
		if !got.Predan() || got.Opis != "predan obilazak" {
			t.Errorf("izgubljen predani list pristigao između upisa i popisa: %+v", got)
		}
	})

	t.Run("prijem između slaganja popisa i paketnog brisanja", func(t *testing.T) {
		srv := noviCvor(t, "posluzitelj")
		repo := NewVodocuvarRepository(srv.db, srv.rec)
		predan := &models.VodocuvarskiList{UserID: ivoIvic, AreaID: 16, Datum: danIve, Opis: "predan obilazak", PredanoAt: &davno}
		nuzno(t, repo.Predaj(ctxRaz, predan, nil))
		sutra := &models.VodocuvarskiList{UserID: ivoIvic, AreaID: 16, Datum: danIve.AddDate(0, 0, 1), Opis: "drugi dan"}
		nuzno(t, repo.Save(ctxRaz, sutra))
		ostariVerzije(t, srv)

		_, err := repo.UpisiSlozeneListove(ctxRaz)
		nuzno(t, err)
		ids, err := popisZaSazimanje(ctxRaz, srv.db, srv.rec, rok)
		nuzno(t, err)

		// Između 2. i 3. koraka stiže kasniji nacrt s laptopa.
		nacrt := &models.VodocuvarskiList{ID: predan.ID, UserID: ivoIvic, AreaID: 16, Datum: danIve, Opis: "kasniji nacrt"}
		vNacrt := verzijaZa(t, EntityVodocuvarski, predan.ID, noviVid(t), nacrt)
		vNacrt.NodeID = "laptop"
		vNacrt.Channel = listChannel(nacrt)
		vNacrt.CreatedAt = davno
		nuzno(t, primiPaket(t, srv, vNacrt))

		if _, err := srv.rec.ObrisiVerzijeUPaketima(ctxRaz, ids); err != nil {
			t.Fatal(err)
		}
		if _, err := ReplaySurface(ctxRaz, srv.db, srv.rec); err != nil {
			t.Fatal(err)
		}
		got := jedanListIve(t, srv)
		if !got.Predan() || got.Opis != "predan obilazak" {
			t.Errorf("izgubljen predani list pristigao između popisa i brisanja: %+v", got)
		}
	})

	t.Run("prekid paketnog brisanja na pola ostavlja ispravnu knjigu", func(t *testing.T) {
		srv := noviCvor(t, "posluzitelj")
		for i := range 8 {
			id := fmt.Sprintf("z-prekid-%02d", i)
			z := models.Zadatak{ID: id, AreaID: 16, ZadanoAt: davno, UpdatedAt: davno}
			for range 3 {
				v := verzijaZa(t, EntityZadaci, id, noviVid(t), z)
				v.CreatedAt = davno
				samoUKnjigu(t, srv, []ledger.Version{v})
			}
		}
		ids, err := popisZaSazimanje(ctxRaz, srv.db, srv.rec, rok)
		nuzno(t, err)
		if len(ids) < 10 {
			t.Fatalf("očekivano barem 10 sažimljivih verzija, ima %d", len(ids))
		}
		// Obriši prvu polovicu, pa simuliraj prekid prije druge polovice.
		pola := len(ids) / 2
		n, err := srv.rec.ObrisiVerzijeUPaketima(ctxRaz, ids[:pola])
		if err != nil || int(n) != pola {
			t.Fatalf("prva polovica: obrisano %d (%v)", n, err)
		}
		if _, err := ReplaySurface(ctxRaz, srv.db, srv.rec); err != nil {
			t.Fatalf("ReplaySurface nakon prekida na pola: %v", err)
		}
		for i := range 8 {
			id := fmt.Sprintf("z-prekid-%02d", i)
			var br int
			nuzno(t, srv.db.QueryRow(`SELECT COUNT(*) FROM vodocuvarski_zadaci WHERE id = ?`, id).Scan(&br))
			if br != 1 {
				t.Errorf("zadatak %s nestao nakon prekida na pola", id)
			}
		}
	})
}
