package web

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"encoding/json"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"gocop/internal/models"
	"gocop/internal/peers"
	"gocop/internal/razmjena"
)

// pozvaniLaptop glumi drugo računalo: primi poziv računala s, pa kod s čeka
// odluku. Kad s potvrdi, i ono potvrdi, a greška njegove potvrde stigne
// kanalom.
func pozvaniLaptop(t *testing.T, s *peers.Service) <-chan error {
	t.Helper()
	_, kljuc, err := ed25519.GenerateKey(nil)
	if err != nil {
		t.Fatal(err)
	}
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { ln.Close() })
	potvrda := make(chan error, 1)
	go func() {
		veza, err := ln.Accept()
		if err != nil {
			potvrda <- err
			return
		}
		res, err := razmjena.AcceptOn(veza, kljuc, razmjena.Identity{Protocol: peers.Protocol, DeviceID: "laptop-vinkovci", Name: "Laptop"})
		if err != nil {
			potvrda <- err
			return
		}
		_, _, err = res.Finish(true, nil)
		potvrda <- err
	}()
	if err := s.DialPair(context.Background(), ln.Addr().String()); err != nil {
		t.Fatal(err)
	}
	return potvrda
}

// Potvrda iz čarobnjaka i iz postavki vrijedi samo uz kod koji je pisao na
// stranici. Uz drugi kod ili bez njega računalo se ne upari, a uparivanje i
// dalje čeka odluku.
func TestPotvrdaUparivanjaTraziKodSaStranice(t *testing.T) {
	m := novaMrezaIzvana(t)
	for ime, rukovatelj := range map[string]func(*peers.Service) http.HandlerFunc{
		"postavke":  func(s *peers.Service) http.HandlerFunc { return (&SettingsHandler{peers: s}).HandlePairConfirm },
		"čarobnjak": func(s *peers.Service) http.HandlerFunc { return NewPairHandler(s, nil, nil, nil).HandleConfirm },
	} {
		t.Run(ime, func(t *testing.T) {
			dnevnik := dnevnikPrograma(t)
			ured := primateljNaDaljinu(t)
			potvrda := pozvaniLaptop(t, ured)
			kod := ured.PairStatus().SAS
			for _, tijelo := range []map[string]any{{"approved": true}, {"approved": true, "sas": kod + "0"}} {
				w := m.lokalno.zovi(t, rukovatelj(ured), "", tijelo)
				if w.Code != http.StatusBadRequest || !strings.Contains(w.Body.String(), "kod na ekranu više ne vrijedi") {
					t.Errorf("potvrda s kodom %v: %d %q", tijelo["sas"], w.Code, w.Body.String())
				}
				if st := ured.PairStatus(); !st.Pending || st.SAS != kod {
					t.Fatalf("uparivanje više ne čeka odluku: %+v", st)
				}
			}
			w := m.lokalno.zovi(t, rukovatelj(ured), "", map[string]any{"approved": true, "sas": kod})
			if w.Code != http.StatusOK || !strings.Contains(w.Body.String(), `"paired":true`) {
				t.Fatalf("potvrda pravim kodom: %d %q", w.Code, w.Body.String())
			}
			select {
			case err := <-potvrda:
				if err != nil {
					t.Errorf("potvrda na drugom računalu: %v", err)
				}
			case <-time.After(30 * time.Second):
				t.Fatal("potvrda na drugom računalu nije stigla za 30 s")
			}
			// u mrežu prima samo prijavljeni administrator, a to ide u dnevnik
			if primio := strings.Contains(dnevnik.String(), `primio je u mrežu računalo "laptop-vinkovci" uparivanjem`); primio != (ime == "postavke") {
				t.Errorf("dnevnik: %s", dnevnik.String())
			}
		})
	}
}

// straniceUparivanja vraća čarobnjak i postavke kako ih vidi administrator
func straniceUparivanja(t *testing.T) (carobnjak, postavke string) {
	t.Helper()
	var c, p bytes.Buffer
	if err := predlozakStranice(t, "uparivanje.html").ExecuteTemplate(&c, "uparivanje.html", PairPageData{}); err != nil {
		t.Fatal(err)
	}
	admin := SettingsPageData{CurrentUser: &models.User{FullName: "Ana Ivić"}, Permissions: &models.UserPermissions{IsGlobalAdmin: true}}
	if err := predlozakStranice(t, "settings.html").ExecuteTemplate(&p, "settings.html", admin); err != nil {
		t.Fatal(err)
	}
	return c.String(), p.String()
}

// Obje stranice uz odluku šalju kod koji čovjek vidi
func TestStraniceUparivanjaSaljuPrikazaniKod(t *testing.T) {
	carobnjak, postavke := straniceUparivanja(t)
	for stranica, dijelovi := range map[string][]string{
		carobnjak: {`id="sas"`, `/api/uparivanje/confirm', {approved, sas: $('sas').textContent,`},
		postavke:  {`id="pair-sas"`, `/api/peers/pair/confirm', {approved, sas: document.getElementById('pair-sas').textContent,`},
	} {
		for _, d := range dijelovi {
			if !strings.Contains(stranica, d) {
				t.Errorf("stranica nema %q", d)
			}
		}
	}
}

// okolinaSkripte je najmanji preglednik za skripte uparivanja: elementi po
// oznaci, stanje koje javlja poslužitelj i poziv koji traje dok ga test ne
// završi (zavrsi)
const okolinaSkripte = `
const elementi = {};
const element = (id) => elementi[id] = elementi[id] || {id, value: '', textContent: '', hidden: false, disabled: false, style: {}, dataset: {},
  classList: {add() {}, remove() {}, replace() {}, toggle() {}}, addEventListener() {}, querySelectorAll: () => [],
  set innerHTML(h) { this.textContent = h.replace(/<[^>]*>/g, ''); }};
const nazovi = element('nazovi');
globalThis.document = {getElementById: element, addEventListener() {}, querySelector: () => null,
  querySelectorAll: (s) => s === '[data-poziv]' ? [nazovi] : []};
globalThis.window = globalThis;
globalThis.location = {search: '', hash: '', pathname: '/'};
let zauzeto = 0; // gumbi postavki koji čekaju odgovor
globalThis.odziv = {gumb: () => { let ceka = true; zauzeto++; return () => { if (ceka) { ceka = false; zauzeto--; } }; }, ponovno() {}};
globalThis.alert = (p) => { throw new Error('alert: ' + p); };
let otkucaj = null;
globalThis.setInterval = (f) => { otkucaj = f; return 1; };
globalThis.clearInterval = () => { otkucaj = null; };
let stanje = {waiting: true}, poziva = 0, zavrsi = null;
globalThis.fetch = (url) => {
  if (url.endsWith('/listen')) stanje = {waiting: true};
  if (url.endsWith('/stop')) stanje = {waiting: false};
  if (url.endsWith('/dial')) {
    poziva++;
    stanje = {waiting: false};
    return new Promise((r) => { zavrsi = (greska) => r({ok: !greska, text: async () => greska, json: async () => stanje}); });
  }
  const sad = stanje;
  return Promise.resolve({ok: true, json: async () => sad, text: async () => ''});
};
const mir = () => new Promise((r) => setTimeout(r, 0));
const osvjezi = async () => { if (otkucaj) await otkucaj(); await mir(); };
const izlaz = [];
`

// pokreniSkriptu izvede skriptu stranice koja sadrži oznaku, pa korake
// testa; što koraci stave u izlaz vrati kao popis. Bez Nodea test se
// preskače.
func pokreniSkriptu(t *testing.T, stranica, oznaka, koraci string) []string {
	t.Helper()
	node, err := exec.LookPath("node")
	if err != nil {
		t.Skip("node nije dostupan; skripta uparivanja se ne izvodi")
	}
	var skripta string
	for _, dio := range strings.Split(stranica, "<script>")[1:] {
		if s, _, _ := strings.Cut(dio, "</script>"); strings.Contains(s, oznaka) {
			skripta = s
		}
	}
	if skripta == "" {
		t.Fatalf("stranica nema skriptu s %q", oznaka)
	}
	put := filepath.Join(t.TempDir(), "uparivanje.js")
	kod := okolinaSkripte + skripta + "\n(async () => {\nawait mir();\n" + koraci + "\nconsole.log(JSON.stringify(izlaz)); process.exit(0);\n})().catch((e) => { console.error(e); process.exit(1); });\n"
	if err := os.WriteFile(put, []byte(kod), 0o600); err != nil {
		t.Fatal(err)
	}
	van, err := exec.Command(node, put).CombinedOutput()
	if err != nil {
		t.Fatalf("node: %v\n%s", err, van)
	}
	var redci []string
	if err := json.Unmarshal(van, &redci); err != nil {
		t.Fatalf("izlaz skripte: %v\n%s", err, van)
	}
	return redci
}

// Neuspio poziv ugasi čekanje, a stranica to kaže. Greška ostaje i kad se
// stanje osvježi, do sljedećeg klika.
func TestStraniceUparivanjaZadrzeGreskuPoziva(t *testing.T) {
	carobnjak, postavke := straniceUparivanja(t)
	for ime, c := range map[string]struct{ stranica, oznaka, status, adresa, zovi, cekaj, prestani string }{
		"čarobnjak": {carobnjak, "function show(st)", "status", "addr", "dial", "listen", "stopListen"},
		"postavke":  {postavke, "function showPairStatus(st)", "pair-status", "pair-addr", "pairDial", "pairListen", "pairStop"},
	} {
		t.Run(ime, func(t *testing.T) {
			koraci := strings.NewReplacer("STATUS", c.status, "ADRESA", c.adresa, "ZOVI", c.zovi, "CEKAJ", c.cekaj, "PRESTANI", c.prestani).Replace(`
const status = element('STATUS');
element('ADRESA').value = '192.0.2.7';
const neuspio = async () => { const p = ZOVI(); await mir(); await osvjezi(); zavrsi('Veza nije uspostavljena.'); await p; await osvjezi(); izlaz.push(status.textContent); };
izlaz.push(status.textContent.slice(0, 7));
await neuspio();
await CEKAJ(); izlaz.push(status.textContent.slice(0, 7));
await PRESTANI(); izlaz.push(status.textContent);
await neuspio();`)
			zeli := []string{"Čeka se", "Veza nije uspostavljena. Ovo računalo više ne čeka poziv.", "Čeka se", "Čekanje je prekinuto.", "Veza nije uspostavljena."}
			if got := pokreniSkriptu(t, c.stranica, c.oznaka, koraci); !slices.Equal(got, zeli) {
				t.Errorf("poruke:\n%q\nočekivano\n%q", got, zeli)
			}
		})
	}
}

// Novo čekanje prekine poziv koji traje: „Nazovi” se odmah otključa, a kasna
// greška starog poziva ne piše ni iznad koda koji čeka odluku, ni umjesto
// novog poziva, ni poslije njih.
func TestKasnaGreskaPozivaSeNePokazuje(t *testing.T) {
	carobnjak, postavke := straniceUparivanja(t)
	for ime, c := range map[string]struct{ stranica, oznaka, status, adresa, kod, zovi, cekaj string }{
		"čarobnjak": {carobnjak, "function show(st)", "status", "addr", "sas", "dial", "listen"},
		"postavke":  {postavke, "function showPairStatus(st)", "pair-status", "pair-addr", "pair-sas", "pairDial", "pairListen"},
	} {
		t.Run(ime, func(t *testing.T) {
			koraci := strings.NewReplacer("STATUS", c.status, "ADRESA", c.adresa, "KOD", c.kod, "ZOVI", c.zovi, "CEKAJ", c.cekaj).Replace(`
const status = element('STATUS');
const slika = (p) => izlaz.push(p + ': ' + status.textContent.slice(0, 18) + ' | zaključano ' + (nazovi.disabled || zauzeto > 0));
const nazoviAdresu = async (a) => { element('ADRESA').value = a; const gotov = ZOVI(); await mir(); await osvjezi(); return {gotov, zavrsi}; };
const naOdluci = {pending: true, sas: '123456', peer: {name: 'laptop-ana', deviceId: 'laptop-ana'}};

const prvi = await nazoviAdresu('192.0.2.7'); slika('zove');
await CEKAJ(); slika('čekanje');
stanje = naOdluci; await osvjezi(); slika('kod ' + element('KOD').textContent);
prvi.zavrsi('Poziv je prekinut.'); await prvi.gotov; slika('kasna greška'); await osvjezi(); slika('osvježeno');
stanje = {waiting: false}; await osvjezi(); slika('nakon odluke');

const drugi = await nazoviAdresu('192.0.2.7'); await CEKAJ();
const treci = await nazoviAdresu('192.0.2.8');
drugi.zavrsi('Poziv je prekinut.'); await drugi.gotov; await osvjezi(); slika('novi poziv');
stanje = naOdluci; treci.zavrsi('Uparivanje već traje.'); await treci.gotov; slika('uz kod');
stanje = {waiting: false}; await osvjezi(); slika('bez koda');

let pusti = null;
globalThis.fetch = ((stari) => (url) => url.endsWith('/listen') ? new Promise((r) => { pusti = () => r(stari(url)); }) : stari(url))(fetch);
const cetvrti = await nazoviAdresu('192.0.2.7');
const cekanje = CEKAJ(); await mir();
cetvrti.zavrsi('Poziv je prekinut.'); await cetvrti.gotov; pusti(); await cekanje; slika('čeka');
stanje = {waiting: false, error: 'Port je zauzet.'}; await osvjezi(); slika('greška čekanja');`)
			zeli := []string{
				"zove: Zovem 192.0.2.7… | zaključano true",
				"čekanje: Čeka se da " + map[string]string{"čarobnjak": "ured na", "postavke": "drugo r"}[ime] + " | zaključano false",
				"kod 123456:  | zaključano false",
				"kasna greška:  | zaključano false",
				"osvježeno:  | zaključano false",
				"nakon odluke:  | zaključano false",
				"novi poziv: Zovem 192.0.2.8… | zaključano true",
				"uz kod:  | zaključano false",
				"bez koda:  | zaključano false",
				"čeka: Čeka se da " + map[string]string{"čarobnjak": "ured na", "postavke": "drugo r"}[ime] + " | zaključano false",
				"greška čekanja: Port je zauzet. | zaključano false",
			}
			if got := pokreniSkriptu(t, c.stranica, c.oznaka, koraci); !slices.Equal(got, zeli) {
				t.Errorf("stranica:\n%s\nočekivano\n%s", strings.Join(got, "\n"), strings.Join(zeli, "\n"))
			}
		})
	}
}

// Odgovor na „Čekaj poziv” koji zakasni ne dira poziv koji je počeo poslije:
// „Zovem…” ostaje, a pokaže se i greška i kod tog poziva. Dok poziv traje,
// drugi klik ne zove ponovno, a prekid čekanja ne briše „Zovem…”.
func TestKasniOdgovorNaCekanjeNePrekidaPoziv(t *testing.T) {
	carobnjak, postavke := straniceUparivanja(t)
	for ime, c := range map[string]struct{ stranica, oznaka, status, adresa, kod, zovi, cekaj, prestani string }{
		"čarobnjak": {carobnjak, "function show(st)", "status", "addr", "sas", "dial", "listen", "stopListen"},
		"postavke":  {postavke, "function showPairStatus(st)", "pair-status", "pair-addr", "pair-sas", "pairDial", "pairListen", "pairStop"},
	} {
		t.Run(ime, func(t *testing.T) {
			koraci := strings.NewReplacer("STATUS", c.status, "ADRESA", c.adresa, "KOD", c.kod, "ZOVI", c.zovi, "CEKAJ", c.cekaj, "PRESTANI", c.prestani).Replace(`
const status = element('STATUS');
const slika = (p) => izlaz.push(p + ': ' + status.textContent + ' | poziva ' + poziva + ', zaključano ' + (nazovi.disabled || zauzeto > 0));
let pusti = null; // poslužitelj čekanje počne odmah, a odgovor stigne kad ga test pusti
globalThis.fetch = ((stari) => (url) => { const o = stari(url); return url.endsWith('/listen') ? new Promise((r) => { pusti = () => r(o); }) : o; })(fetch);
element('ADRESA').value = '192.0.2.7';
const cekajPaZovi = async () => { const cekanje = CEKAJ(); const poziv = ZOVI(); await mir(); return {cekanje, poziv}; };

let p = await cekajPaZovi(); pusti(); await p.cekanje; await osvjezi(); slika('odgovor stigao');
await ZOVI(); slika('drugi klik');
await PRESTANI(); slika('prekid čekanja');
zavrsi('Veza nije uspostavljena.'); await p.poziv; await osvjezi(); slika('greška');

p = await cekajPaZovi(); zavrsi('Veza nije uspostavljena.'); await p.poziv; pusti(); await p.cekanje; await osvjezi(); slika('odgovor iza greške');

p = await cekajPaZovi(); pusti(); await p.cekanje;
stanje = {pending: true, sas: '123456', peer: {name: 'laptop-ana', deviceId: 'laptop-ana'}};
zavrsi(''); await p.poziv; slika('kod ' + element('KOD').textContent);`)
			zeli := []string{
				"odgovor stigao: Zovem 192.0.2.7… | poziva 1, zaključano true",
				"drugi klik: Zovem 192.0.2.7… | poziva 1, zaključano true",
				"prekid čekanja: Zovem 192.0.2.7… | poziva 1, zaključano true",
				"greška: Veza nije uspostavljena. Ovo računalo više ne čeka poziv. | poziva 1, zaključano false",
				"odgovor iza greške: Veza nije uspostavljena. | poziva 2, zaključano false",
				"kod 123456:  | poziva 3, zaključano false",
			}
			if got := pokreniSkriptu(t, c.stranica, c.oznaka, koraci); !slices.Equal(got, zeli) {
				t.Errorf("stranica:\n%s\nočekivano\n%s", strings.Join(got, "\n"), strings.Join(zeli, "\n"))
			}
		})
	}
}

// Dok poziv traje, čarobnjak ne pokreće novi, gumbi su zaključani, a
// „Zovem…” ostaje na ekranu. Novo čekanje prekine poziv i otključa gumbe.
func TestCarobnjakZakljucaPozivDokTraje(t *testing.T) {
	carobnjak, _ := straniceUparivanja(t)
	got := pokreniSkriptu(t, carobnjak, "function show(st)", `
const status = element('status');
const slika = (p) => izlaz.push(p + ': ' + status.textContent + ' | poziva ' + poziva + ', zaključano ' + nazovi.disabled);
const prvi = dial('192.0.2.7'); await mir(); await osvjezi(); slika('zove');
await dial('192.0.2.7'); await dial('192.0.2.8'); slika('drugi klik');
globalThis.fetch = ((stari) => (url) => url.endsWith('/discover') ? Promise.resolve({ok: true, json: async () => ({found: [{name: 'laptop-ana', addr: '192.0.2.8'}]})}) : stari(url))(fetch);
let popis = ''; Object.defineProperty(element('found'), 'innerHTML', {set(h) { popis = h; }});
await discover(); izlaz.push('pronađeno zaključano: ' + popis.includes('data-poziv disabled'));
await listen(); slika('čekanje');
zavrsi('Poziv je prekinut.'); await prvi; slika('prvi poziv gotov');
await discover(); izlaz.push('pronađeno zaključano: ' + popis.includes('data-poziv disabled'));`)
	zeli := []string{
		"zove: Zovem 192.0.2.7… | poziva 1, zaključano true",
		"drugi klik: Zovem 192.0.2.7… | poziva 1, zaključano true",
		"pronađeno zaključano: true",
		"čekanje: Čeka se da ured nazove ovo računalo… | poziva 1, zaključano false",
		"prvi poziv gotov: Čeka se da ured nazove ovo računalo… | poziva 1, zaključano false",
		"pronađeno zaključano: false",
	}
	if !slices.Equal(got, zeli) {
		t.Errorf("čarobnjak:\n%q\nočekivano\n%q", got, zeli)
	}
	if n := strings.Count(carobnjak, `data-poziv onclick="dial()"`); n != 1 {
		t.Errorf("gumb Nazovi se ne zaključava: %d", n)
	}
}
