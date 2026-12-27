package pomocnik

import (
	"context"
	"errors"
	"log"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"gocop/internal/models"
	"gocop/internal/peers"
)

// laznaRazmjena daje zadano stanje razmjene
type laznaRazmjena struct {
	st  *peers.Status
	err error
}

func (l laznaRazmjena) Status(context.Context, bool) (*peers.Status, error) { return l.st, l.err }

// sadRacunala je izmišljeni trenutak testova stanja računala
var sadRacunala = time.Date(2026, 12, 5, 12, 0, 0, 0, time.Local)

// stanjeProbe: ovo računalo i dva izmišljena u mreži, jedno zaostaje
func stanjeProbe() *peers.Status {
	ok := sadRacunala.Add(-20 * time.Minute)
	staro := sadRacunala.Add(-30 * time.Hour)
	p1 := peers.PeerStatus{Peer: peers.Peer{Name: "Ured"}, Reachability: "online", Backlog: 3}
	p1.State.LastOK = &ok
	p2 := peers.PeerStatus{Peer: peers.Peer{Name: "Teren"}, Reachability: "offline", Backlog: 40, RazlicitProgram: true,
		Clanstvo: peers.Nevazenje{ZastoNevazi: peers.NevaziBezPotvrde}}
	p2.State.LastOK, p2.State.Fails, p2.State.LastError = &staro, 5, "dial tcp 100.101.102.103:7443: veza odbijena, token=tajna123"
	p2.Program = "0.0.1"
	return &peers.Status{NodeName: "Probno računalo", Program: "0.0.9", Gradnja: "0.0.9 (proba)", Online: 1, Total: 2,
		LastOK: &ok, Peers: []peers.PeerStatus{p1, p2, {Peer: peers.Peer{Name: "Novo"}, Reachability: "never"}},
		// namjerno promijenjeno: N05-PR29 ukida UpozorenjeTekst; adresa u
		// imenu računala i dalje mora otpasti
		Upozorenja: []peers.Upozorenje{{Vrsta: peers.UpozorenjeBezAdrese, Racunalo: "Teren (100.64.0.7)"}}}
}

func izvoriRacunalaProbe(st *peers.Status, dnevnik string) IzvoriRacunala {
	return IzvoriRacunala{Razmjena: laznaRazmjena{st: st}, Dnevnik: dnevnik, Sat: func() time.Time { return sadRacunala },
		ZadnjeIzdanje: func() (time.Time, bool, error) { return sadRacunala.Add(-5 * time.Hour), true, nil }}
}

func izvediRacunalo(t *testing.T, iz IzvoriRacunala, k Korisnik) StanjeRacunalaJa {
	t.Helper()
	rez, err := AlatiRacunala(iz)[0].Izvedi(context.Background(), k, nil)
	if err != nil {
		t.Fatal(err)
	}
	return rez.(StanjeRacunalaJa)
}

func TestGetNodeStatus(t *testing.T) {
	dnevnik := filepath.Join(t.TempDir(), "gocop.log")
	if err := os.WriteFile(dnevnik, []byte("2026/12/04 09:00:00 razmjena: greška stara dva dana\n"+
		"2026/12/05 08:00:00 prognoza: izdanje gotovo\n"+
		"2026/12/05 09:00:00 razmjena: Teren nije uspio na [fd7a:115c:a1e0::1]:7443, lozinka=tajna Bearer abc.def\n"+
		"2026/12/05 10:00:00 karta: preskačem pločicu\n"+
		"nastavak bez vremena: error\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	iz := izvoriRacunalaProbe(stanjeProbe(), dnevnik)

	// svatko vidi inačicu, razmjenu, zaostatak i prognozu
	ana := izvediRacunalo(t, iz, korisnik("aanic", false))
	if ana.Computer != "Probno računalo" || ana.Version != "0.0.9" || ana.LastExchangeAt == nil || ana.ExchangeNote != "" ||
		ana.ComputersOnline != 1 || ana.ComputersTotal != 2 || ana.PendingRecords != 40 || ana.ForecastAgeHours == nil ||
		*ana.ForecastAgeHours != 5 || ana.LastForecastAt.Location() != models.Zagreb {
		t.Errorf("korisnik: %+v", ana)
	}
	if ana.Network != nil || ana.Log != nil || ana.Alerts != nil || ana.Note != samoAdminRacunala {
		t.Errorf("korisnik vidi samo zajedničko: %+v", ana)
	}

	// administrator vidi i računala u mreži i dnevnik, bez tajni
	admin := izvediRacunalo(t, iz, korisnik("admin", true))
	if len(admin.Network) != 3 || admin.Note != "" || len(admin.Alerts) != 1 || admin.Alerts[0] != "Teren (…): nema nijednu poznatu adresu, pa ga ovaj čvor ne može nazvati." {
		t.Fatalf("administrator: %+v", admin)
	}
	teren := admin.Network[1]
	if teren.Reachability != "nije na mreži" || teren.PendingRecords != 40 || teren.FailsInRow != 5 || !teren.DifferentVersion ||
		teren.Version != "0.0.1" || teren.MemberProblem == "" || strings.Contains(teren.LastError, "tajna123") ||
		strings.Contains(teren.LastError, "100.") || strings.Contains(teren.LastError, "7443") {
		t.Errorf("drugo računalo: %+v", teren)
	}
	if admin.Network[0].Reachability != "na mreži" || admin.Network[2].Reachability != "još se nije javilo" ||
		admin.Network[2].LastExchangeAt != nil {
		t.Errorf("dostupnost: %+v", admin.Network)
	}
	l := admin.Log
	if l == nil || l.Errors != 1 || l.Warnings != 1 || len(l.Lines) != 2 || l.Note != "" {
		t.Fatalf("dnevnik: %+v", l)
	}
	if g := l.Lines[0]; g.Kind != vrstaGreskeDnev || strings.Contains(g.Text, "tajna") || strings.Contains(g.Text, "abc.def") ||
		strings.Contains(g.Text, "fd7a") || strings.Contains(g.Text, "7443") ||
		!strings.HasPrefix(g.Text, "razmjena: Teren nije uspio") || g.At.Location() != models.Zagreb {
		t.Errorf("redak greške: %+v", g)
	}
	if u := l.Lines[1]; u.Kind != vrstaUpozorenjaDnv || u.Text != "karta: preskačem pločicu" {
		t.Errorf("redak upozorenja: %+v", u)
	}
}

// Računalo primljeno na daljinu nema naziv, pa mu je ime oznaka.
func TestRacunaloBezNazivaImaOznaku(t *testing.T) {
	got := racunalaMreze([]peers.PeerStatus{{Peer: peers.Peer{NodeID: "laptop-ilok"}}, {Peer: peers.Peer{NodeID: "ured", Name: "Ured Vukovar"}}})
	if len(got) != 2 || got[0].Name != "laptop-ilok" || got[1].Name != "Ured Vukovar" {
		t.Errorf("imena: %+v", got)
	}
}

// Zadnje izdanje koje se ne da pročitati nije „nema izdanja”; uzrok ide samo
// u dnevnik programa.
func TestGetNodeStatusIzdanjeNecitljivo(t *testing.T) {
	var dnevnik strings.Builder
	stari := log.Writer()
	log.SetOutput(&dnevnik)
	t.Cleanup(func() { log.SetOutput(stari) })
	iz := izvoriRacunalaProbe(stanjeProbe(), "")
	iz.ZadnjeIzdanje = func() (time.Time, bool, error) { return time.Time{}, false, errors.New("disk I/O") }
	out := izvediRacunalo(t, iz, korisnik("aanic", false))
	if out.ForecastNote != izdanjeNecitljivo || out.LastForecastAt != nil || !strings.Contains(dnevnik.String(), "disk I/O") {
		t.Errorf("nečitljivo izdanje: %+v, dnevnik %q", out, dnevnik.String())
	}
}

// bez razmjene, izdanja i dnevnika polja kažu zašto nema podatka
func TestGetNodeStatusBezPodataka(t *testing.T) {
	iz := IzvoriRacunala{Razmjena: laznaRazmjena{st: &peers.Status{NodeName: "Samo", Program: "0.0.9"}}}
	out := izvediRacunalo(t, iz, korisnik("admin", true))
	if out.ExchangeNote != bezRazmjene || out.ForecastNote != bezIzdanja || out.LastForecastAt != nil || out.PendingRecords != 0 ||
		out.Log == nil || out.Log.Note != bezDnevnika || out.Network == nil || len(out.Network) != 0 {
		t.Errorf("bez podataka: %+v", out)
	}
	iz.Dnevnik = filepath.Join(t.TempDir(), "nema.log")
	if out := izvediRacunalo(t, iz, korisnik("admin", true)); out.Log.Note != bezDnevnika {
		t.Errorf("dnevnika nema: %+v", out.Log)
	}
	iz.Dnevnik = t.TempDir() // mapa umjesto datoteke
	if out := izvediRacunalo(t, iz, korisnik("admin", true)); out.Log.Note != dnevnikSeNeCita {
		t.Errorf("dnevnik se ne čita: %+v", out.Log)
	}
	errProbe := errors.New("izmišljena greška")
	if _, err := AlatiRacunala(IzvoriRacunala{Razmjena: laznaRazmjena{err: errProbe}})[0].Izvedi(context.Background(),
		korisnik("admin", true), nil); !errors.Is(err, errProbe) {
		t.Errorf("greška razmjene: %v", err)
	}
}

// dnevnik se čita s kraja, od prvog cijelog retka, i daje najviše 20
// zadnjih redaka
func TestKrajDnevnika(t *testing.T) {
	var b strings.Builder
	for i := range 30 {
		b.WriteString(sadRacunala.Add(time.Duration(i-30) * time.Minute).Format(oblikVremenaDnev))
		b.WriteString(" razmjena: greška broj ")
		b.WriteString(strings.Repeat("x", i))
		b.WriteString("\n")
	}
	staza := filepath.Join(t.TempDir(), "gocop.log")
	if err := os.WriteFile(staza, []byte(b.String()), 0o600); err != nil {
		t.Fatal(err)
	}
	if l := citajDnevnik(staza, sadRacunala); l.Errors != 30 || len(l.Lines) != najviseRedakaDnev ||
		!strings.HasSuffix(l.Lines[19].Text, strings.Repeat("x", 29)) {
		t.Errorf("dvadeset zadnjih od trideset: %d %d", l.Errors, len(l.Lines))
	}
	kraj, err := krajDatoteke(staza, 100)
	if err != nil || len(kraj) >= 100 || !strings.HasPrefix(string(kraj), "2026/") {
		t.Errorf("kraj od cijelog retka: %q %v", kraj, err)
	}
}

// Za pitanje kad je izdana prognoza model je zvao get_node_status, jer mu je
// opis to nudio. Sat izdanja daju alati prognoze, pa ga opis računala više ne
// obećava, a opisi prognoze ga imenuju.
func TestOpisIzdanjaPrognoze(t *testing.T) {
	opis := map[string]string{}
	for _, a := range append(AlatiRacunala(IzvoriRacunala{}), alatGetForecast(IzvoriPrognoze{}), alatGetForecastsSummary(IzvoriPrognoze{})) {
		opis[a.Ime] = a.Opis
	}
	if strings.Contains(opis["get_node_status"], "zadnje izdanje prognoze") {
		t.Errorf("get_node_status još nudi izdanje prognoze: %s", opis["get_node_status"])
	}
	for _, ime := range []string{"get_forecast", "get_forecasts_summary"} {
		if !strings.Contains(opis[ime], "issue.issued_at") {
			t.Errorf("%s ne kaže gdje je sat izdanja: %s", ime, opis[ime])
		}
	}
}
