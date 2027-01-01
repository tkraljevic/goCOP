package peers

// Nadzorna ploča na jednom čvoru, bez mreže: upozorenja ljudskim jezikom,
// redoslijed i dostupnost čvorova te ploča kad se baza ne može pročitati.

import (
	"bytes"
	"log"
	"reflect"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"gocop/internal/razmjena"
)

// zakljucaniDnevnik je siguran spremnik za hvatanje dnevnika programa u testu
type zakljucaniDnevnik struct {
	mu  sync.Mutex
	buf bytes.Buffer
}

func (z *zakljucaniDnevnik) Write(p []byte) (int, error) {
	z.mu.Lock()
	defer z.mu.Unlock()
	return z.buf.Write(p)
}

func (z *zakljucaniDnevnik) tekst() string {
	z.mu.Lock()
	defer z.mu.Unlock()
	return z.buf.String()
}

// Ploča kaže što ne štima: čvor bez mreže i čvor bez poznatih čvorova samo
// to; inače isključenu automatsku razmjenu, razmjenu koja nije uspjela ili
// davno, čvor bez članstva, čvor koji ne odgovara, bez adrese (naučena
// adresa vrijedi kao adresa) ili na drugom izdanju programa, i mrežu bez
// ijedne javne adrese. Rečenice provjerava razmjenarijecima.
func TestUpozorenjaPloce(t *testing.T) {
	s := rubniCvor(t, "cop-osijek")
	every := 5 * time.Minute
	sada := time.Date(2026, 10, 13, 12, 0, 0, 0, time.UTC)
	davno := sada.Add(-2 * time.Hour)
	mreza := &Network{Name: "Hrvatske vode"}

	if a := s.alerts(&Status{}, every, sada); !reflect.DeepEqual(a, []Upozorenje{{Vrsta: UpozorenjeBezMreze}}) {
		t.Errorf("bez mreže: %v", a)
	}
	if a := s.alerts(&Status{Network: mreza}, every, sada); !reflect.DeepEqual(a, []Upozorenje{{Vrsta: UpozorenjeBezRacunala}}) {
		t.Errorf("bez čvorova: %v", a)
	}

	st := &Status{Network: mreza, Program: "0.0.38", Total: 5, LastOK: &davno, Peers: []PeerStatus{
		{Peer: Peer{NodeID: "ured-vukovar", Name: "Ured Vukovar", Addresses: []string{"192.0.2.10:4710"}}, Member: true,
			State: SyncState{Program: "0.0.36", LastOK: &davno}},
		{Peer: Peer{NodeID: "laptop-baranja"}, Clanstvo: Nevazenje{ZastoNevazi: NevaziBezPotvrde},
			State: SyncState{Fails: 3, LastError: "veza odbijena"}},
		{Peer: Peer{NodeID: "laptop-ilok", Name: "Laptop Ilok", Addresses: []string{"192.0.2.11:4710"}}, Member: true,
			State: SyncState{Fails: 4, LastOK: &davno, LastError: "istek roka", ProgramPoznat: true}},
		{Peer: Peer{NodeID: "stari-cvor", Name: "Stari čvor", Addresses: []string{"192.0.2.12:4710"}}, Member: true,
			State: SyncState{ProgramPoznat: true}},
		{Peer: Peer{NodeID: "laptop-vukovar", Name: "Laptop Vukovar"}, Member: true,
			State: SyncState{Naucene: []string{"192.168.24.70:4710"}}},
	}}
	a := s.alerts(st, every, sada)
	ocekivano := []Upozorenje{
		{Vrsta: UpozorenjeRucnaRazmjena},
		{Vrsta: UpozorenjeDugoBezRazmjene, Kad: davno},
		{Vrsta: UpozorenjeDrugiProgram, Racunalo: "Ured Vukovar", Program: "0.0.36", Nas: "0.0.38"},
		{Vrsta: UpozorenjeNijeClan, Racunalo: "laptop-baranja", Clanstvo: Nevazenje{ZastoNevazi: NevaziBezPotvrde}},
		{Vrsta: UpozorenjeNeOdgovara, Racunalo: "laptop-baranja", Broj: 3},
		{Vrsta: UpozorenjeBezAdrese, Racunalo: "laptop-baranja"},
		{Vrsta: UpozorenjeNeOdgovara, Racunalo: "Laptop Ilok", Broj: 4, Kad: davno},
		{Vrsta: UpozorenjeProgramBezIzdanja, Racunalo: "Laptop Ilok", Nas: "0.0.38"},
		{Vrsta: UpozorenjeBezJavneAdrese},
	}
	if !reflect.DeepEqual(a, ocekivano) {
		t.Errorf("upozorenja:\n%+v\nočekivano:\n%+v", a, ocekivano)
	}

	// svježa razmjena, uključena automatska, stalno izložen čvor: tiho
	nedavno := sada.Add(-time.Minute)
	st = &Status{Network: mreza, AutoSync: true, Total: 1, LastOK: &nedavno, Peers: []PeerStatus{
		{Peer: Peer{NodeID: "ured-vukovar", Name: "Ured Vukovar", IsBootstrap: true, Addresses: []string{"ured.example:4710"}}, Member: true,
			State: SyncState{LastOK: &nedavno}},
	}}
	if a := s.alerts(st, every, sada); len(a) != 0 {
		t.Errorf("sve u redu, a ploča javlja: %v", a)
	}
	// razmjena još nije uspjela ni s kim
	st.LastOK, st.Peers[0].State.LastOK = nil, nil
	if a := s.alerts(st, every, sada); !reflect.DeepEqual(a, []Upozorenje{{Vrsta: UpozorenjeNijednaRazmjena}}) {
		t.Errorf("bez ijedne razmjene: %v", a)
	}
	st.LastOK, st.Peers[0].State.LastOK = &nedavno, &nedavno

	// javnu adresu ima ovaj čvor sam
	st.Peers[0].IsBootstrap = false
	if _, err := s.PublicAddress(ctxRub, s.node.ID, "cop-osijek.example:4710", ""); err != nil {
		t.Fatal(err)
	}
	if a := s.alerts(st, every, sada); len(a) != 0 {
		t.Errorf("ovaj čvor ima javnu adresu, a ploča javlja: %v", a)
	}
}

// imaUpozorenje javlja ima li među upozorenjima ploče u
func imaUpozorenje(svi []Upozorenje, u Upozorenje) bool {
	return slices.ContainsFunc(svi, func(x Upozorenje) bool { return reflect.DeepEqual(x, u) })
}

// Adresa koju je ovaj čvor naučio stoji na ploči uz čvor i vrijedi kao
// poznata adresa: čvor bez adrese u zapisu koji ima naučenu adresu nema
// upozorenje da ga ovaj čvor ne može nazvati.
func TestPlocaZnaNauceneAdrese(t *testing.T) {
	s := rubnaMreza(t, "cop-osijek")
	if err := s.SavePeer(ctxRub, Peer{NodeID: "laptop-baranja", Name: "Laptop Baranja", PublicKey: javniKljuc(t)}); err != nil {
		t.Fatal(err)
	}
	bezAdrese := Upozorenje{Vrsta: UpozorenjeBezAdrese, Racunalo: "Laptop Baranja"}
	st, err := s.Status(ctxRub, false)
	if err != nil || !imaUpozorenje(st.Upozorenja, bezAdrese) {
		t.Fatalf("prije učenja: %+v %v", st, err)
	}
	s.upisiNaucenu(ctxRub, "laptop-baranja", "192.168.24.70:4710", time.Now())
	st, err = s.Status(ctxRub, false)
	if err != nil {
		t.Fatal(err)
	}
	if len(st.Peers) != 1 || !slices.Equal(st.Peers[0].State.Naucene, []string{"192.168.24.70:4710"}) || imaUpozorenje(st.Upozorenja, bezAdrese) {
		t.Errorf("nakon učenja: %+v, upozorenja %v", st.Peers, st.Upozorenja)
	}
}

// upisiStanje upisuje zadnju uspješnu razmjenu s čvorom
func upisiStanje(t *testing.T, s *Service, id string, zadnjiPut time.Time, neuspjeha int) {
	t.Helper()
	if _, err := s.db.Exec(`INSERT INTO peer_sync (node_id, last_attempt, last_ok, fails) VALUES (?, ?, ?, ?)`, id, zadnjiPut, zadnjiPut, neuspjeha); err != nil {
		t.Fatal(err)
	}
}

// Na ploči su prvo čvorovi na mreži, pa oni koji šute, pa oni s kojima
// razmjene još nije bilo, unutar toga po imenu (i stalno izloženi čvor, koji
// popis čvorova daje prvi). Čvor s kojim je razmjena nedavno uspjela na
// mreži je i kad ga ovaj ne može nazvati.
func TestPlocaRedoslijedIDostupnost(t *testing.T) {
	s := rubnaMreza(t, "cop-osijek")
	clan := izmisljeniKljuc(t)
	m, err := s.izdajClanstvo(ctxRub, "ured-vukovar", clan)
	if err != nil {
		t.Fatal(err)
	}
	if err := s.saveMembership(ctxRub, m); err != nil {
		t.Fatal(err)
	}
	sada := time.Now().UTC()
	for _, p := range []struct {
		id, ime string
		kljuc   string
		stalni  bool
	}{
		{"ured-vukovar", "Ured Vukovar", razmjena.PublicKeyString(clan), false},
		{"laptop-baranja", "Laptop Baranja", javniKljuc(t), false},
		{"zeta-ured", "Zeta Ured", javniKljuc(t), true},
		{"novi-b", "Novi B", javniKljuc(t), false},
		{"novi-a", "Novi A", javniKljuc(t), false},
	} {
		if err := s.SavePeer(ctxRub, Peer{NodeID: p.id, Name: p.ime, PublicKey: p.kljuc, Addresses: []string{"192.0.2.20:4710"}, IsBootstrap: p.stalni}); err != nil {
			t.Fatal(err)
		}
	}
	upisiStanje(t, s, "ured-vukovar", sada.Add(-time.Minute), 1)
	upisiStanje(t, s, "laptop-baranja", sada.Add(-2*time.Hour), 0)
	// zadnja razmjena s uredom stigla je kroz tunel, a ovaj ga ne može nazvati
	if _, err := s.db.Exec(`UPDATE peer_sync SET put = 'tunel' WHERE node_id = 'ured-vukovar'`); err != nil {
		t.Fatal(err)
	}

	st, err := s.Status(ctxRub, true)
	if err != nil {
		t.Fatal(err)
	}
	var redom []string
	for _, p := range st.Peers {
		redom = append(redom, p.NodeID+" "+p.Reachability)
	}
	if want := []string{"ured-vukovar online", "laptop-baranja offline", "novi-a never", "novi-b never", "zeta-ured never"}; !slices.Equal(redom, want) {
		t.Errorf("redoslijed %v, očekivano %v", redom, want)
	}
	if st.Online != 1 || st.Total != 5 || st.LastOK == nil || !st.Peers[0].SamoDolazi || st.Peers[1].SamoDolazi {
		t.Errorf("ploča: online %d, ukupno %d, zadnje %v, samo dolazi %v/%v", st.Online, st.Total, st.LastOK, st.Peers[0].SamoDolazi, st.Peers[1].SamoDolazi)
	}
	if !st.Peers[0].Member || st.Peers[0].ClanstvoNepoznato || st.Peers[1].Member || st.Peers[1].ClanstvoNepoznato || st.Peers[1].Clanstvo.ZastoNevazi != NevaziBezPotvrde {
		t.Errorf("članstvo: %+v %+v", st.Peers[0], st.Peers[1])
	}
	if st.LanDiscovered != nil {
		t.Error("čvor bez pronalaženja pitao je lokalnu mrežu")
	}
	s.ports.Discovery = 4712
	s.pronadji = func(string, time.Duration, int) ([]razmjena.Found, error) {
		return []razmjena.Found{{DeviceID: "teren-novi"}}, nil
	}
	st, err = s.Status(ctxRub, true)
	if err != nil {
		t.Fatal(err)
	}
	if len(st.LanDiscovered) != 1 || st.LanDiscovered[0].DeviceID != "teren-novi" {
		t.Errorf("pronalaženje u lokalnoj mreži: %+v", st.LanDiscovered)
	}
}

// Kad se popis članstava ne da pročitati, ploča ipak nastaje, za svako
// računalo označava da mu se članstvo ne zna, ne javlja da računala nisu
// članovi mreže i javlja da se članstva nisu dala pročitati (a grešku baze
// zapisuje u dnevnik programa). Računalo izvan mreže ne dobiva to upozorenje.
func TestPlocaKadSeClanstvaNeCitaju(t *testing.T) {
	s := rubnaMreza(t, "cop-osijek")
	sada := time.Now().UTC()
	if err := s.SavePeer(ctxRub, Peer{NodeID: "ured-vukovar", Name: "Ured Vukovar", PublicKey: javniKljuc(t), Addresses: []string{"ured.example:4710"}, IsBootstrap: true}); err != nil {
		t.Fatal(err)
	}
	if err := s.SavePeer(ctxRub, Peer{NodeID: "laptop-baranja", Name: "Laptop Baranja", PublicKey: javniKljuc(t)}); err != nil {
		t.Fatal(err)
	}
	upisiStanje(t, s, "ured-vukovar", sada.Add(-time.Minute), 0)
	pokvariTablicu(t, s, "memberships")

	var dn zakljucaniDnevnik
	stari := log.Writer()
	log.SetOutput(&dn)
	t.Cleanup(func() { log.SetOutput(stari) })

	st, err := s.Status(ctxRub, false)
	if err != nil {
		t.Fatal(err)
	}
	if len(st.Peers) != 2 {
		t.Fatalf("očekivana 2 računala, dobiveno %d", len(st.Peers))
	}
	for _, p := range st.Peers {
		if p.Member || !p.ClanstvoNepoznato || p.Clanstvo.ZastoNevazi != NevaziClanstvoNecitljivo {
			t.Errorf("nečitljiva članstva za %s: Member=%v Nepoznato=%v Clanstvo=%+v", p.NodeID, p.Member, p.ClanstvoNepoznato, p.Clanstvo)
		}
	}
	necitljivo := 0
	for _, u := range st.Upozorenja {
		if u.Vrsta == UpozorenjeNijeClan || u.Vrsta == UpozorenjeBezAdrese {
			t.Errorf("lažno upozorenje kad se članstva ne čitaju: %+v", u)
		}
		if u.Vrsta == UpozorenjeClanstvaNecitljiva {
			necitljivo++
		}
	}
	if necitljivo != 1 {
		t.Errorf("upozorenje za nečitljiva članstva javilo se %d puta, očekivano 1: %+v", necitljivo, st.Upozorenja)
	}
	if !strings.Contains(dn.tekst(), "popis članstava se ne da pročitati") {
		t.Errorf("greška čitanja članstava nije zapisana u dnevnik programa: %q", dn.tekst())
	}

	// računalo izvan mreže ne dobiva upozorenje o nečitljivim članstvima mreže
	izvan := rubniCvor(t, "samotni-ured")
	pokvariTablicu(t, izvan, "memberships")
	stIzvan, err := izvan.Status(ctxRub, false)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(stIzvan.Upozorenja, []Upozorenje{{Vrsta: UpozorenjeBezMreze}}) {
		t.Errorf("izvan mreže uz pokvarena članstva: %+v", stIzvan.Upozorenja)
	}
}

// Ploča bez popisa čvorova ili stanja razmjene javlja grešku; stanje koje
// se ne da pročitati također.
func TestPlocaKadBazaNeRadi(t *testing.T) {
	s := rubnaMreza(t, "cop-osijek")
	if err := s.SavePeer(ctxRub, Peer{NodeID: "ured-vukovar", PublicKey: javniKljuc(t)}); err != nil {
		t.Fatal(err)
	}
	pokvariTablicu(t, s, "peer_sync")
	if _, err := s.Status(ctxRub, false); err == nil {
		t.Error("ploča bez stanja razmjene")
	}
	if _, err := s.db.Exec(`CREATE TABLE peer_sync (node_id TEXT, their_frontier TEXT, last_attempt DATETIME, last_ok DATETIME, last_error TEXT,
		applied INTEGER, sent INTEGER, duration_ms INTEGER, fails INTEGER, program TEXT, gradnja TEXT, program_poznat INTEGER, tailscale TEXT,
		mogucnosti TEXT, vrste TEXT, ceka_nadogradnju INTEGER, mogucnosti_poznate INTEGER, adrese TEXT)`); err != nil {
		t.Fatal(err)
	}
	if _, err := s.db.Exec(`INSERT INTO peer_sync (node_id, their_frontier, last_error) VALUES ('ured-vukovar', '{}', NULL)`); err != nil {
		t.Fatal(err)
	}
	if _, err := s.syncStates(ctxRub); err == nil {
		t.Error("nečitljivo stanje razmjene je pročitano")
	}
	pokvariTablicu(t, s, "peers")
	if _, err := s.Status(ctxRub, false); err == nil {
		t.Error("ploča bez popisa čvorova")
	}
	if sazetak := s.SyncAll(ctxRub); len(sazetak) != 1 || sazetak[KljucSvih].Greska == nil {
		t.Errorf("razmjena sa svima bez popisa čvorova: %v", sazetak)
	}
}
