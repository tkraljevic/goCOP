package peers_test

import (
	"context"
	"database/sql"
	"fmt"
	"net"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"gocop/internal/brisanjekanala"
	"gocop/internal/db"
	"gocop/internal/ledger"
	"gocop/internal/models"
	"gocop/internal/peers"
	"gocop/internal/pretplate"
	"gocop/internal/razmjenarijecima"
	"gocop/internal/repository"
)

// freePort je port na kojem nitko ne sluša: upravo je bio slobodan i
// zatvoren je. Za čvor koji sluša je noviServis, jer zatvoren port do
// pokretanja čvora zna uzeti netko drugi.
func freePort(t *testing.T) int {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	return ln.Addr().(*net.TCPAddr).Port
}

// slusalica je TCP slušalica na loopbacku, na portu koji bira sustav,
// otvorena do kraja testa. Sluša baš na 127.0.0.1, adresi koju testovi
// zovu: na macOS-u netko drugi smije otvoriti 127.0.0.1 na portu na kojem
// već sluša :port, pa bi veze na 127.0.0.1 išle njemu.
func slusalica(t *testing.T) net.Listener {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { ln.Close() })
	return ln
}

// noviServis je peers.NewService čiji portovi razmjene i uparivanja ostaju
// otvoreni od izbora do kraja testa (SlusajNa), pa ih nitko drugi ne može
// uzeti. Brisanje kanala ima goCOP-ove korake, kao u programu.
func noviServis(t *testing.T, database *sql.DB, rec *ledger.Recorder, n *peers.Node) *peers.Service {
	t.Helper()
	razmjene, uparivanje := slusalica(t), slusalica(t)
	ports := peers.Ports{Exchange: razmjene.Addr().(*net.TCPAddr).Port, Pair: uparivanje.Addr().(*net.TCPAddr).Port}
	svc, err := peers.NewService(database, rec, n, ports)
	if err != nil {
		t.Fatal(err)
	}
	svc.SlusajNa(razmjene, uparivanje)
	if err := brisanjekanala.Prijavi(svc); err != nil {
		t.Fatal(err)
	}
	svc.PostaviPretplate(pretplate.NovaTablica(database, svc.PretplatePromijenjene))
	return svc
}

// pretplateNa su goCOP-ove pretplate čvora nad njegovom bazom, kakve mu
// program postavi (cmd/gocop, postaviPretplate)
func pretplateNa(n *node) *pretplate.Tablica {
	return pretplate.NovaTablica(n.db, n.svc.PretplatePromijenjene)
}

// posluzi prima razmjene čvora dok traje ctx. Ako razmjena stane s greškom
// dok test traje, greška ide u ispis testa: bez nje bi test pao tek kasnije,
// kao da se čvor ne javlja.
func posluzi(t *testing.T, ctx context.Context, svc *peers.Service) {
	t.Helper()
	stala := make(chan error, 1)
	pricekaj := peers.PratiPoslove(svc)
	go func() { stala <- svc.Serve(ctx) }()
	t.Cleanup(func() {
		select {
		case err := <-stala:
			if err != nil {
				t.Errorf("razmjena čvora %s je stala: %v", svc.Node().ID, err)
			}
		default:
		}
		// primljene razmjene završe prije nego što test zatvori bazu
		pricekaj()
	})
}

// nazovi: tko nazove čvor koga, koji je upravo počeo čekati uparivanje.
// Čekanje kreće u svojoj gorutini; pod punim opterećenjem stroja (svi
// paketi s race detectorom) zna trebati više od nekoliko sekundi. Kad koga
// prestane čekati, zvati dalje nema smisla. Kad ne uspije, ispis kaže prvu
// grešku poziva i zašto koga ne čeka.
func nazovi(t *testing.T, ctx context.Context, tko, koga *node) {
	t.Helper()
	var prva, err error
	for i := 0; i < 200; i++ {
		if err = tko.svc.DialPair(ctx, fmt.Sprintf("127.0.0.1:%d", koga.svc.Ports().Pair)); err == nil {
			return
		}
		if prva == nil {
			prva = err
		}
		if st := koga.svc.PairStatus(); !st.Waiting && !st.Pending {
			t.Fatalf("nazivanje: %v; %s više ne čeka: %+v", prva, koga.id, st)
		}
		time.Sleep(50 * time.Millisecond)
	}
	t.Fatalf("nazivanje: %v (zadnja: %v); %s: %+v", prva, err, koga.id, koga.svc.PairStatus())
}

// node je jedan goCOP čvor u testu: vlastita baza, ključ, portovi
type node struct {
	id       string
	db       *sql.DB
	svc      *peers.Service
	rec      *ledger.Recorder
	stations *repository.StationRepository
	sections *repository.SectionRepository
}

// startNode diže čvor na izmišljenom skupu sektora P (testdata/sektor-p):
// letva Primjerovo mjerodavna je za dionice P.1.1 i P.1.2
func startNode(t *testing.T, ctx context.Context, id string) *node {
	t.Helper()
	db.KoristiIzmisljenePodatke(t)
	dir := t.TempDir()
	dbPath := filepath.Join(dir, "gocop.db")
	database, err := db.BazaIzPredloska(dbPath)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { database.Close() })
	if _, err := db.SeedInitialData(database); err != nil {
		t.Fatal(err)
	}

	rec := ledger.New(database, id)
	n, err := peers.LoadNode(dbPath, id, "test-"+id, "test")
	if err != nil {
		t.Fatal(err)
	}
	svc := noviServis(t, database, rec, n)
	svc.OnApplied(func(ctx context.Context, versions []ledger.Version) error {
		return repository.ApplyVersions(ctx, database, rec, versions)
	})
	posluzi(t, ctx, svc)

	return &node{id: id, db: database, svc: svc, rec: rec,
		stations: repository.NewStationRepository(database, rec),
		sections: repository.NewSectionRepository(database, rec)}
}

// pair upari dva čvora kao što bi to dva čovjeka učinila: jedan čeka,
// drugi nazove, oba vide isti kod i oba potvrde
func pair(t *testing.T, ctx context.Context, a, b *node) {
	t.Helper()
	pairIshod(t, ctx, a, b)
}

// pairIshod je pair koji vraća ishod uparivanja na A i na B
func pairIshod(t *testing.T, ctx context.Context, a, b *node) (outA, outB peers.PairOutcome) {
	t.Helper()
	if err := a.svc.StartListening(); err != nil {
		t.Fatal(err)
	}
	nazovi(t, ctx, b, a)
	for i := 0; i < 50 && !a.svc.PairStatus().Pending; i++ {
		time.Sleep(50 * time.Millisecond)
	}
	sa, sb := a.svc.PairStatus(), b.svc.PairStatus()
	if !sa.Pending || !sb.Pending || sa.SAS != sb.SAS {
		t.Fatalf("oba ekrana moraju čekati s istim kodom: a=%+v b=%+v", sa, sb)
	}

	type result struct {
		out peers.PairOutcome
		err error
	}
	done := make(chan result, 1)
	go func() {
		out, err := a.svc.ConfirmPair(ctx, a.svc.PairStatus().SAS, true, true)
		done <- result{out, err}
	}()
	outB, err := b.svc.ConfirmPair(ctx, b.svc.PairStatus().SAS, true, true)
	if err != nil || !outB.Paired {
		t.Fatalf("potvrda na B: %+v err=%v", outB, err)
	}
	ra := <-done
	if ra.err != nil || !ra.out.Paired {
		t.Fatalf("potvrda na A: %+v err=%v", ra.out, ra.err)
	}
	t.Logf("uparivanje: A → %q | B → %q", razmjenarijecima.Uparivanje(ra.out), razmjenarijecima.Uparivanje(outB))
	return ra.out, outB
}

// founder osniva mrežu na čvoru — prvi korak prije ikakve razmjene
func founder(t *testing.T, ctx context.Context, n *node, name string) {
	t.Helper()
	if err := n.svc.CreateNetwork(ctx, name); err != nil {
		t.Fatalf("osnivanje mreže: %v", err)
	}
	if info := n.svc.NetworkInfo(); info == nil || !info.CanAdmit {
		t.Fatalf("osnivač mora držati ključ mreže: %+v", info)
	}
}

func stationNote(t *testing.T, n *node, name string) string {
	t.Helper()
	list, err := n.stations.ListStations(context.Background(), name, "", "", false)
	if err != nil {
		t.Fatal(err)
	}
	for _, s := range list {
		if s.Name == name {
			return s.Notes
		}
	}
	t.Fatalf("postaja %q nije na čvoru %s", name, n.id)
	return ""
}

func editStationNote(t *testing.T, n *node, name, note string) {
	t.Helper()
	ctx := context.Background()
	list, _ := n.stations.ListStations(ctx, name, "", "", false)
	for _, s := range list {
		if s.Name == name {
			s.Notes = note
			if err := n.stations.UpdateStation(ctx, &s); err != nil {
				t.Fatal(err)
			}
			return
		}
	}
	t.Fatalf("postaja %q nije na čvoru %s", name, n.id)
}

// Dva čvora, svaki sa svojom bazom i ključem: upare se preko loopbacka,
// jedan promijeni postaju bez znanja drugog, razmjena to prenese, a
// površina na drugom čvoru pokazuje promjenu. Ponovljena razmjena ne
// mijenja ništa.
func TestDvaCvoraSeUpareISinkroniziraju(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()

	a := startNode(t, ctx, "cop-osijek")
	b := startNode(t, ctx, "laptop-vinkovci")
	founder(t, ctx, a, "Hrvatske vode")
	pair(t, ctx, a, b)

	if info := b.svc.NetworkInfo(); info == nil || info.Name != "Hrvatske vode" || info.CanAdmit {
		t.Fatalf("B je morao biti primljen u mrežu kao član bez ključa: %+v", info)
	}

	pa, _ := a.svc.ListPeers(ctx)
	pb, _ := b.svc.ListPeers(ctx)
	if len(pa) != 1 || len(pb) != 1 || pa[0].NodeID != b.id || pb[0].NodeID != a.id {
		t.Fatalf("nakon uparivanja svaki mora znati za drugoga: a=%+v b=%+v", pa, pb)
	}

	// A mijenja Primjerovo; B to još ne zna
	editStationNote(t, a, "Primjerovo", "izmjena na Osijeku")
	if got := stationNote(t, b, "Primjerovo"); got == "izmjena na Osijeku" {
		t.Fatal("B ne bi smio znati za izmjenu prije razmjene")
	}

	// B nazove A — razmjena
	applied, sent, err := b.svc.SyncWith(ctx, a.id)
	if err != nil {
		t.Fatalf("razmjena: %v", err)
	}
	if applied == 0 {
		t.Errorf("B je morao primiti barem jednu verziju, primio %d (poslao %d)", applied, sent)
	}
	if got := stationNote(t, b, "Primjerovo"); got != "izmjena na Osijeku" {
		t.Errorf("površina na B nije osvježena: napomena %q", got)
	}

	// A je poslao izmjenu; njegova ploča ne smije poslane verzije brojati
	// kao da još čekaju (granica B-a se pamtila s početka razmjene)
	var zaostaje int
	for i := 0; i < 40; i++ {
		zaostaje = -1
		if st, err := a.svc.Status(ctx, false); err == nil {
			for _, ps := range st.Peers {
				if ps.NodeID == b.id && ps.State.LastOK != nil {
					zaostaje = ps.Backlog
				}
			}
		}
		if zaostaje == 0 {
			break
		}
		time.Sleep(50 * time.Millisecond)
	}
	if zaostaje != 0 {
		t.Errorf("nakon razmjene A broji %d verzija koje B još nema", zaostaje)
	}

	// ista razmjena još jednom: ništa novo
	applied, _, err = b.svc.SyncWith(ctx, a.id)
	if err != nil {
		t.Fatalf("ponovljena razmjena: %v", err)
	}
	if applied != 0 {
		t.Errorf("ponovljena razmjena ne smije primiti ništa, primila %d", applied)
	}

	// obrnuti smjer: B mijenja, A nazove B
	editStationNote(t, b, "Primjerovo", "ispravak iz Vinkovaca")
	if _, _, err := a.svc.SyncWith(ctx, b.id); err != nil {
		t.Fatalf("razmjena A→B: %v", err)
	}
	if got := stationNote(t, a, "Primjerovo"); got != "ispravak iz Vinkovaca" {
		t.Errorf("površina na A nije osvježena: napomena %q", got)
	}

	// povijest na oba čvora nosi obje izmjene, s izvornim autorima
	var stID string
	list, _ := a.stations.ListStations(ctx, "Primjerovo", "", "", false)
	for _, s := range list {
		if s.Name == "Primjerovo" {
			stID = s.ID.String()
		}
	}
	for _, n := range []*node{a, b} {
		hist, _ := n.rec.History(ctx, repository.EntityStations, stID)
		if len(hist) < 2 || hist[0].NodeID != b.id || hist[1].NodeID != a.id {
			t.Errorf("povijest na %s: %d verzija, autori %v", n.id, len(hist), authors(hist))
		}
	}
}

// Nepoznat čvor — ispravan ključ, ali nikad uparen — ne dobiva razmjenu
func TestNeupareniCvorNeDobivaRazmjenu(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	a := startNode(t, ctx, "cop-osijek")
	stranger := startNode(t, ctx, "nepoznati")
	founder(t, ctx, a, "Hrvatske vode")
	founder(t, ctx, stranger, "Tuđa mreža")

	// stranac "zna" za A (ručno upisana adresa i ključ), ali A ne zna za njega
	if err := stranger.svc.SavePeer(ctx, peers.Peer{
		NodeID: a.id, Name: "A", PublicKey: a.svc.Node().PublicKey(),
		Addresses: []string{fmt.Sprintf("127.0.0.1:%d", a.svc.Ports().Exchange)},
	}); err != nil {
		t.Fatal(err)
	}
	editStationNote(t, a, "Primjerovo", "tajna izmjena")

	if _, _, err := stranger.svc.SyncWith(ctx, a.id); err == nil {
		t.Error("neupareni čvor je dobio razmjenu — A ga je morao odbiti na vratima")
	}
	if got := stationNote(t, stranger, "Primjerovo"); got == "tajna izmjena" {
		t.Error("izmjena je procurila neuparenom čvoru")
	}
}

// Uklanjanje putuje: vodomjer maknut s poddionice na jednom čvoru nestaje
// iz izvedene veze i na drugom
func TestArhiviranjePutujeMedjuCvorovima(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()

	a := startNode(t, ctx, "cop-osijek")
	b := startNode(t, ctx, "laptop-vinkovci")
	founder(t, ctx, a, "Hrvatske vode")
	pair(t, ctx, a, b)

	var st models.Station
	list, _ := a.stations.ListStations(ctx, "Primjerovo", "", "", false)
	for _, s := range list {
		if s.Name == "Primjerovo" {
			st = s
		}
	}
	removed := st.SectionCodes[0]
	sec, err := a.sections.GetSectionByCode(removed)
	if err != nil || sec == nil {
		t.Fatalf("dionica %s: %v", removed, err)
	}
	for i := range sec.Parts {
		var keep []string
		for _, id := range sec.Parts[i].StationIDs {
			if id != st.ID.String() {
				keep = append(keep, id)
			}
		}
		sec.Parts[i].StationIDs = keep
		// vodomjer se uz dionicu veže i po nazivu iz dokumentacije, pa se
		// s poddionice miče i njegov redak, inače ga upis veže natrag
		var letve []models.GaugeItem
		for _, g := range sec.Parts[i].Gauges {
			if !strings.HasPrefix(g.StationName, st.Name) {
				letve = append(letve, g)
			}
		}
		sec.Parts[i].Gauges = letve
	}
	if err := a.sections.SaveSection(ctx, sec); err != nil {
		t.Fatal(err)
	}
	if _, _, err := b.svc.SyncWith(ctx, a.id); err != nil {
		t.Fatal(err)
	}

	onB, _ := b.stations.GetSectionCodesForStation(ctx, st.ID)
	for _, c := range onB {
		if c == removed {
			t.Errorf("veza %s uklonjena na A još postoji na B", removed)
		}
	}
	if len(onB) != len(st.SectionCodes)-1 {
		t.Errorf("B ima %d veza, očekivano %d", len(onB), len(st.SectionCodes)-1)
	}
}

func authors(h []ledger.Version) []string {
	var out []string
	for _, v := range h {
		out = append(out, v.NodeID)
	}
	return out
}

// Član bez ključa mreže može upariti outsidera, ali ga NE MOŽE primiti:
// outsider ostaje poznat, a razmjena mu se odbija na svakom čvoru.
// To je scenarij "jedan admin uparuje pogrešan laptop".
func TestClanBezKljucaNeMozePrimitiOutsidera(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()

	a := startNode(t, ctx, "cop-osijek")
	b := startNode(t, ctx, "laptop-vinkovci")
	outsider := startNode(t, ctx, "tudji-laptop")
	founder(t, ctx, a, "Hrvatske vode")
	pair(t, ctx, a, b) // B je član, bez ključa

	// B (bez ključa) uparuje outsidera
	if err := b.svc.StartListening(); err != nil {
		t.Fatal(err)
	}
	nazovi(t, ctx, outsider, b)
	for i := 0; i < 50 && !b.svc.PairStatus().Pending; i++ {
		time.Sleep(50 * time.Millisecond)
	}
	type result struct {
		out peers.PairOutcome
		err error
	}
	done := make(chan result, 1)
	go func() {
		out, err := b.svc.ConfirmPair(ctx, b.svc.PairStatus().SAS, true, true)
		done <- result{out, err}
	}()
	outO, err := outsider.svc.ConfirmPair(ctx, outsider.svc.PairStatus().SAS, true, true)
	if err != nil {
		t.Errorf("potvrda outsidera: %v", err)
	}
	rb := <-done
	if !rb.out.Paired || rb.out.Member {
		t.Errorf("B je uparen s outsiderom ali ga ne smije primiti: %+v", rb.out)
	}
	if outsider.svc.NetworkInfo() != nil {
		t.Errorf("outsider ne smije dobiti mrežu od člana bez ključa: %+v (poruka: %q)", outsider.svc.NetworkInfo(), razmjenarijecima.Uparivanje(outO))
	}

	// razmjena je odbijena u oba smjera
	editStationNote(t, b, "Primjerovo", "povjerljivo")
	if _, _, err := outsider.svc.SyncWith(ctx, b.id); err == nil {
		t.Error("outsider je dobio razmjenu od člana")
	}
	if _, _, err := b.svc.SyncWith(ctx, outsider.id); err == nil {
		t.Error("član je razmijenio s outsiderom")
	}
	if got := stationNote(t, outsider, "Primjerovo"); got == "povjerljivo" {
		t.Error("podatak je procurio outsideru")
	}
}

// Dvije organizacije s istim programom: uparivanje uspije kao ceremonija,
// ali nijedna ne prima drugu — dva mrežna ključa nemaju ništa zajedničko
func TestDvijeMrezeNemajuNistaZajednicko(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()

	hv := startNode(t, ctx, "cop-osijek")
	hu := startNode(t, ctx, "vizugy-budapest")
	founder(t, ctx, hv, "Hrvatske vode")
	founder(t, ctx, hu, "Országos Vízügyi")

	if err := hv.svc.StartListening(); err != nil {
		t.Fatal(err)
	}
	nazovi(t, ctx, hu, hv)
	for i := 0; i < 50 && !hv.svc.PairStatus().Pending; i++ {
		time.Sleep(50 * time.Millisecond)
	}
	type result struct {
		out peers.PairOutcome
		err error
	}
	done := make(chan result, 1)
	go func() {
		out, err := hv.svc.ConfirmPair(ctx, hv.svc.PairStatus().SAS, true, true)
		done <- result{out, err}
	}()
	outHU, err := hu.svc.ConfirmPair(ctx, hu.svc.PairStatus().SAS, true, true)
	if err != nil {
		t.Errorf("potvrda HU: %v", err)
	}
	rHV := <-done
	if rHV.out.Member || outHU.Member {
		t.Errorf("čvorovi različitih mreža ne smiju postati članovi: HV=%+v HU=%+v", rHV.out, outHU)
	}
	if hv.svc.NetworkInfo().Name != "Hrvatske vode" || hu.svc.NetworkInfo().Name != "Országos Vízügyi" {
		t.Error("uparivanje ne smije promijeniti mrežu nijednog čvora")
	}
	if _, _, err := hu.svc.SyncWith(ctx, hv.id); err == nil {
		t.Error("razmjena između mreža je prošla")
	}
}

// Opoziv putuje: nakon opoziva na A i sinkronizacije, B više ne prima
// opozvanog — a opozvani ne prima nikoga
func TestOpozivClanstvaPutuje(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
	defer cancel()

	a := startNode(t, ctx, "cop-osijek")
	b := startNode(t, ctx, "laptop-vinkovci")
	c := startNode(t, ctx, "laptop-zupanja")
	founder(t, ctx, a, "Hrvatske vode")
	pair(t, ctx, a, b)
	pair(t, ctx, a, c)

	// B i C se međusobno uparuju kao dva člana (nijedan nema ključ) — članovi su
	if err := b.svc.StartListening(); err != nil {
		t.Fatal(err)
	}
	nazovi(t, ctx, c, b)
	for i := 0; i < 50 && !b.svc.PairStatus().Pending; i++ {
		time.Sleep(50 * time.Millisecond)
	}
	potvrdaB := make(chan error, 1)
	go func() {
		_, err := b.svc.ConfirmPair(ctx, b.svc.PairStatus().SAS, true, true)
		potvrdaB <- err
	}()
	if out, err := c.svc.ConfirmPair(ctx, c.svc.PairStatus().SAS, true, true); err != nil || !out.Member {
		t.Fatalf("dva člana iste mreže moraju si vjerovati nakon uparivanja: %+v, %v", out, err)
	}
	if err := <-potvrdaB; err != nil {
		t.Fatalf("potvrda na B: %v", err)
	}
	if _, _, err := c.svc.SyncWith(ctx, b.id); err != nil {
		t.Fatalf("članovi B i C moraju razmjenjivati: %v", err)
	}

	// A opoziva C; B to sazna sinkronizacijom s A
	if _, err := a.svc.RevokeMembership(ctx, c.id); err != nil {
		t.Fatal(err)
	}
	if _, _, err := b.svc.SyncWith(ctx, a.id); err != nil {
		t.Fatal(err)
	}
	if _, _, err := c.svc.SyncWith(ctx, b.id); err == nil {
		t.Error("opozvani čvor je i dalje dobio razmjenu od B")
	}
	if _, _, err := b.svc.SyncWith(ctx, c.id); err == nil {
		t.Error("B je razmijenio s opozvanim čvorom")
	}
}
