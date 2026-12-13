package pomocnik

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"gocop/internal/models"
)

// lazniModel vraća zadane odgovore redom i pamti što je dobio
type lazniModel struct {
	odgovori []Poruka
	err      error
	errNa    int // err tek na tom upitu (1 je prvi); 0 je na svakom
	upiti    [][]Poruka
	alati    [][]OpisAlata
	izbori   []IzborAlata
}

func (l *lazniModel) Odgovori(_ context.Context, poruke []Poruka, alati []OpisAlata, izbor IzborAlata) (Poruka, error) {
	l.upiti = append(l.upiti, append([]Poruka(nil), poruke...))
	l.izbori = append(l.izbori, izbor)
	l.alati = append(l.alati, alati)
	if l.err != nil && (l.errNa == 0 || l.errNa == len(l.upiti)) {
		return Poruka{}, l.err
	}
	if len(l.odgovori) == 0 {
		return Poruka{Role: "assistant", ToolCalls: []PozivAlat{poziv("x", "get_readings", `{}`)}}, nil
	}
	o := l.odgovori[0]
	l.odgovori = l.odgovori[1:]
	return o, nil
}

// pozivModela je odgovor modela s jednim pozivom alata koji korisnik vidi
func pozivModela() Poruka {
	return Poruka{Role: "assistant", ToolCalls: []PozivAlat{poziv("p", "get_readings", `{}`)}}
}

func (l *lazniModel) Naziv() string { return "Probni model" }
func (l *lazniModel) Vanjski() bool { return true }

func poziv(id, ime, arg string) PozivAlat {
	return PozivAlat{ID: id, Type: "function", Function: FunkcijaPoziv{Name: ime, Arguments: arg}}
}

func tekstModela(s string) Poruka { return Poruka{Role: "assistant", Content: s} }

// probniRazgovor: vodočuvar vidi Očitanja (get_readings), a alat
// Administracije ne
func probniRazgovor(t *testing.T, m *lazniModel) (*Razgovor, Korisnik, *lazniZapis, *int) {
	t.Helper()
	var citanja, admin int
	zapis := &lazniZapis{}
	s, err := Novi(Postavke{Moduli: lazneVidljivosti{v: models.Visibility{models.ModuleReadings: true}}, Zapis: zapis,
		Sat: stalniSat(), Alati: []Alat{
			alatModula("get_readings", models.ModuleReadings, &citanja),
			alatModula("get_node_status", models.ModuleAdmin, &admin),
		}})
	if err != nil {
		t.Fatal(err)
	}
	return NoviRazgovor(s, m, stalniSat()), izmisljeni("aanic", vodocuvar()), zapis, &admin
}

// Model dobije samo alate koje korisnik vidi, pozove alat, a odgovor
// nosi tekst, pozvane alate i model; poziv je u zapisu s izvorom letvica.
func TestPitajZoveAlateKorisnika(t *testing.T) {
	m := &lazniModel{odgovori: []Poruka{
		{Role: "assistant", ToolCalls: []PozivAlat{poziv("1", "get_readings", `{"station":"p"}`), poziv("2", "get_readings", ``)}},
		tekstModela("  Voda je 312 cm, očitanje u 7 h.  "),
	}}
	r, k, zapis, _ := probniRazgovor(t, m)
	odg, err := r.Pitaj(context.Background(), k, "Koliko je voda?", nil)
	if err != nil {
		t.Fatal(err)
	}
	if odg.Tekst != "Voda je 312 cm, očitanje u 7 h." || odg.Model != "Probni model" || !odg.Vanjski {
		t.Errorf("odgovor %+v", odg)
	}
	if strings.Join(odg.Pogledala, ",") != "get_readings" {
		t.Errorf("pogledala %v", odg.Pogledala)
	}
	if len(m.alati[0]) != 1 || m.alati[0][0].Function.Name != "get_readings" {
		t.Errorf("model je dobio alate %+v", m.alati[0])
	}
	if len(zapis.pozivi) != 2 || zapis.pozivi[0].Izvor != IzvorLetvica || zapis.pozivi[1].Ulaz != "{}" {
		t.Errorf("zapis %+v", zapis.pozivi)
	}
	drugi := m.upiti[1]
	if n := len(drugi); n != 5 || drugi[3].Role != "tool" || drugi[3].ToolCallID != "1" || drugi[3].Content != `"aanic"` {
		t.Errorf("drugi upit %+v", drugi)
	}
	if !strings.HasPrefix(drugi[1].Content, "Sada je 10. 3. 2026. u 08:30 (po hrvatskom vremenu).\n\nKoliko je voda?") {
		t.Errorf("pitanje bez vremena po hrvatskom: %s", drugi[1].Content)
	}
}

// Alat izvan korisnikovih modula se ne izvodi; model dobije grešku kao
// tekst, a poziv ostaje u zapisu kao odbijen. Neispravan JSON ne ide u
// alat.
func TestPitajSkriveniAlatINeispravniArgumenti(t *testing.T) {
	m := &lazniModel{odgovori: []Poruka{
		{Role: "assistant", ToolCalls: []PozivAlat{poziv("1", "get_node_status", `{}`), poziv("2", "get_readings", `{"a":`)}},
		tekstModela("Ne mogu to provjeriti."),
	}}
	r, k, zapis, admin := probniRazgovor(t, m)
	odg, err := r.Pitaj(context.Background(), k, "Stanje čvora?", nil)
	if err != nil {
		t.Fatal(err)
	}
	if *admin != 0 || len(odg.Pogledala) != 0 {
		t.Errorf("skriveni alat izveden: %d, %v", *admin, odg.Pogledala)
	}
	if len(zapis.pozivi) != 1 || zapis.pozivi[0].Ishod != IshodOdbijen {
		t.Errorf("zapis %+v", zapis.pozivi)
	}
	tool := m.upiti[1]
	if !strings.HasPrefix(tool[3].Content, "Greška: ") || !strings.Contains(tool[4].Content, "nisu ispravan JSON") {
		t.Errorf("greške modelu: %q, %q", tool[3].Content, tool[4].Content)
	}
}

// Model koji u jednom odgovoru pozove 200 alata: izvodi se najviše
// najvisePozivaPoKoraku, višak ne ide u zapis ni u razgovor, a model dobije
// jednu grešku. I greške ulaze u granicu pročitanog.
func TestPitajNajvisePozivaPoKoraku(t *testing.T) {
	pozivi := make([]PozivAlat, 200)
	for i := range pozivi {
		pozivi[i] = poziv(fmt.Sprint(i), "get_node_status", `{}`)
	}
	m := &lazniModel{odgovori: []Poruka{{Role: "assistant", ToolCalls: pozivi}, tekstModela("Ne mogu.")}}
	r, k, zapis, admin := probniRazgovor(t, m)
	if _, err := r.Pitaj(context.Background(), k, "Stanje čvora?", nil); err != nil {
		t.Fatal(err)
	}
	drugi := m.upiti[1]
	if *admin != 0 || len(zapis.pozivi) != najvisePozivaPoKoraku || len(drugi) != 3+najvisePozivaPoKoraku ||
		len(drugi[2].ToolCalls) != najvisePozivaPoKoraku {
		t.Fatalf("izvedeno %d, zapisano %d, poruka %d", *admin, len(zapis.pozivi), len(drugi))
	}
	if zadnji := drugi[len(drugi)-1].Content; !strings.HasPrefix(zadnji, "Greška: ") || !strings.Contains(zadnji, "ostalih 192 nije izvedeno") {
		t.Errorf("zadnji rezultat %q", zadnji)
	}
	tijek := tijekRazgovora{r: r, k: k, vidjeno: map[string]bool{}}
	tijek.korak(context.Background(), Poruka{Role: "assistant", ToolCalls: []PozivAlat{poziv("1", "get_readings", `{"a":`)}})
	if tijek.procitano != len([]rune(tijek.poruke[1].Content)) || tijek.procitano == 0 {
		t.Errorf("greška nije u granici pročitanog: %d", tijek.procitano)
	}
}

// Model koji samo zove alate nakon najviše koraka mora odgovoriti bez
// novih poziva. Alati i u zadnjem upitu ostaju isti, da poslužitelj modela
// ne čita početak iznova, a pozivi iz zadnjeg odgovora se ne izvode.
func TestPitajNajviseKoraka(t *testing.T) {
	m := &lazniModel{}
	r, k, zapis, _ := probniRazgovor(t, m)
	odgovori := make([]Poruka, najviseKoraka)
	for i := range odgovori {
		odgovori[i] = Poruka{Role: "assistant", ToolCalls: []PozivAlat{poziv("x", "get_readings", `{}`)}}
	}
	zadnji := tekstModela("Stigla sam pročitati očitanja.")
	zadnji.ToolCalls = []PozivAlat{poziv("y", "get_readings", `{}`)}
	m.odgovori = append(odgovori, zadnji)
	odg, err := r.Pitaj(context.Background(), k, "Sve o svemu", nil)
	if err != nil || odg.Tekst != "Stigla sam pročitati očitanja." {
		t.Fatalf("%+v, %v", odg, err)
	}
	if len(m.upiti) != najviseKoraka+1 {
		t.Fatalf("%d upita", len(m.upiti))
	}
	prvi := jsonAlata(t, m.alati[0])
	if z := jsonAlata(t, m.alati[najviseKoraka]); len(m.alati[0]) == 0 || z != prvi {
		t.Errorf("alati u zadnjem upitu nisu isti kao u prvom: %s", z)
	}
	if n := len(zapis.pozivi); n != najviseKoraka {
		t.Errorf("izvedeno %d poziva, a treba %d: poziv iz zadnjeg odgovora ne smije se izvesti", n, najviseKoraka)
	}
}

// Kad model ni u zadnjem krugu ne napiše odgovor, nego vrati samo pozive,
// korisnik dobije objašnjenje umjesto greške, pozivi se ne izvode, a zapis
// za učenje kaže da je odgovor bio prazan.
func TestPitajZadnjiKrugSamoPozivi(t *testing.T) {
	m := &lazniModel{}
	r, k, zapis, _ := probniRazgovor(t, m)
	h := &hvatacTijeka{}
	r.PostaviZapisivac(h)
	for range najviseKoraka + 1 {
		m.odgovori = append(m.odgovori, Poruka{Role: "assistant", ToolCalls: []PozivAlat{poziv("x", "get_readings", `{}`)}})
	}
	odg, err := r.Pitaj(context.Background(), k, "Sve o svemu", nil)
	if err != nil || odg.Tekst != odgovorBezSlaganja {
		t.Fatalf("%+v, %v", odg, err)
	}
	if n := len(zapis.pozivi); n != najviseKoraka {
		t.Errorf("izvedeno %d poziva, a treba %d", n, najviseKoraka)
	}
	if len(h.tijekovi) != 1 || h.tijekovi[0].Prekid != PrekidPrazno {
		t.Errorf("zapis: %+v", h.tijekovi)
	}
}

// Letvica prvo čita alatom (Odluke 13. 12. 2026.): dok nijedan alat nije
// pozvan, poziv je obavezan, a poslije po volji modela.
func TestPrviKrugObavezanAlat(t *testing.T) {
	m := &lazniModel{odgovori: []Poruka{
		{Role: "assistant", ToolCalls: []PozivAlat{poziv("1", "get_readings", `{}`)}},
		tekstModela("Voda je 312 cm."),
	}}
	r, k, _, _ := probniRazgovor(t, m)
	h := &hvatacTijeka{}
	r.PostaviZapisivac(h)
	odg, err := r.Pitaj(context.Background(), k, "Koliko je voda?", nil)
	if err != nil || odg.Tekst != "Voda je 312 cm." {
		t.Fatalf("%+v, %v", odg, err)
	}
	if len(m.izbori) != 2 || m.izbori[0] != AlatObavezan || m.izbori[1] != AlatPoIzboru {
		t.Errorf("izbori %v", m.izbori)
	}
	if h.tijekovi[0].Prekid != "" {
		t.Errorf("prekid %q", h.tijekovi[0].Prekid)
	}
}

// Model koji odgovori tekstom bez ijednog alata jednom dobije podsjetnik;
// njegov tekst ne ide u razgovor. Kad tada pozove alat, odgovor je njegov.
func TestBezAlataPodsjetnik(t *testing.T) {
	m := &lazniModel{odgovori: []Poruka{
		tekstModela("Rukovoditelj je Izmišljeni Primjer."),
		{Role: "assistant", ToolCalls: []PozivAlat{poziv("1", "get_readings", `{}`)}},
		tekstModela("Voda je 312 cm."),
	}}
	r, k, _, _ := probniRazgovor(t, m)
	odg, err := r.Pitaj(context.Background(), k, "Tko je rukovoditelj?", nil)
	if err != nil || odg.Tekst != "Voda je 312 cm." {
		t.Fatalf("%+v, %v", odg, err)
	}
	if len(m.izbori) != 3 || m.izbori[1] != AlatObavezan || m.izbori[2] != AlatPoIzboru {
		t.Errorf("izbori %v", m.izbori)
	}
	drugi := m.upiti[1]
	if z := drugi[len(drugi)-1]; z.Role != "user" || z.Content != podsjetnikNaAlat {
		t.Errorf("zadnja poruka drugog upita: %+v", z)
	}
	for _, p := range drugi {
		if strings.Contains(p.Content, "Izmišljeni") {
			t.Error("izmišljeni tekst je ostao u razgovoru")
		}
	}
}

// Kad model ni poslije podsjetnika ne pozove alat (uzivo3: izmišljena
// imena), korisnik ne dobije njegov tekst nego zamjenski, a zapis prekid
// „bez alata”.
func TestBezAlataZamjenskiOdgovor(t *testing.T) {
	m := &lazniModel{odgovori: []Poruka{tekstModela("Izmišljeno."), tekstModela("Opet izmišljeno.")}}
	r, k, _, _ := probniRazgovor(t, m)
	h := &hvatacTijeka{}
	r.PostaviZapisivac(h)
	odg, err := r.Pitaj(context.Background(), k, "Tko je rukovoditelj?", nil)
	if err != nil || odg.Tekst != odgovorBezAlata {
		t.Errorf("%+v, %v", odg, err)
	}
	if len(h.tijekovi) != 1 || h.tijekovi[0].Prekid != PrekidBezAlata {
		t.Errorf("zapis %+v", h.tijekovi)
	}
	if len(m.upiti) != 2 {
		t.Errorf("%d upita", len(m.upiti))
	}
}

// Krivo ime letve: alat javi grešku, a model je objasni. Korisnik dobije
// modelov tekst, ne zamjenski odgovor, jer model nije ništa izmislio.
func TestGreskaAlataProlazi(t *testing.T) {
	objasnjenje := "Letve Nepostojeća nema u programu. Provjeri ime letve."
	m := &lazniModel{odgovori: []Poruka{
		{Role: "assistant", ToolCalls: []PozivAlat{poziv("1", "get_station", `{"station":"Nepostojeća"}`)}},
		tekstModela(objasnjenje)}}
	r, k, _, _ := probniRazgovor(t, m)
	h := &hvatacTijeka{}
	r.PostaviZapisivac(h)
	odg, err := r.Pitaj(context.Background(), k, "Koliki je vodostaj na Nepostojećoj?", nil)
	if err != nil || odg.Tekst != objasnjenje {
		t.Fatalf("%+v, %v", odg, err)
	}
	if len(odg.Pogledala) != 0 {
		t.Errorf("pogledala %v", odg.Pogledala)
	}
	if len(h.tijekovi) != 1 || h.tijekovi[0].Prekid != "" {
		t.Errorf("zapis %+v", h.tijekovi)
	}
	// model je dobio grešku alata, a ne podatak
	drugi := m.upiti[1]
	if zadnja := drugi[len(drugi)-1]; zadnja.Role != "tool" || !strings.HasPrefix(zadnja.Content, "Greška: ") {
		t.Errorf("rezultat alata %+v", zadnja)
	}
}

// Uputa i alati su isti bajt po bajt u svakom upitu, i od pitanja do
// pitanja u različitim minutama: poslužitelj modela ponovno koristi već
// pročitan početak. Sat je na početku pitanja.
func TestPocetakIstiUSvakomUpitu(t *testing.T) {
	m := &lazniModel{}
	r, k, _, _ := probniRazgovor(t, m)
	sati := []time.Time{time.Date(2026, 12, 12, 9, 0, 0, 0, time.UTC), time.Date(2026, 12, 12, 9, 1, 0, 0, time.UTC)}
	for i, sat := range sati {
		r.sat = func() time.Time { return sat }
		m.odgovori = []Poruka{{Role: "assistant", ToolCalls: []PozivAlat{poziv("x", "get_readings", `{}`)}},
			tekstModela("U redu.")}
		if _, err := r.Pitaj(context.Background(), k, "Kakvo je stanje?", nil); err != nil {
			t.Fatal(err)
		}
		pitanje := m.upiti[2*i][1].Content
		if want := fmt.Sprintf("Sada je 12. 12. 2026. u 10:0%d (po hrvatskom vremenu).\n\nKakvo je stanje?", i); pitanje != want {
			t.Errorf("pitanje %d: %q", i, pitanje)
		}
	}
	if len(m.upiti) != 4 {
		t.Fatalf("%d upita", len(m.upiti))
	}
	uputa := m.upiti[0][0].Content
	alati := jsonAlata(t, m.alati[0])
	for i := range m.upiti {
		if m.upiti[i][0].Content != uputa || jsonAlata(t, m.alati[i]) != alati {
			t.Errorf("upit %d: drukčiji početak", i)
		}
	}
	if strings.Contains(uputa, "Sada je") {
		t.Error("sat je u uputi")
	}
}

// Prazno pitanje, greška modela i prazan odgovor su greške.
func TestPitajGreske(t *testing.T) {
	r, k, _, _ := probniRazgovor(t, &lazniModel{})
	if _, err := r.Pitaj(context.Background(), k, "   ", nil); !errors.Is(err, ErrPraznoPitanje) {
		t.Errorf("prazno pitanje: %v", err)
	}
	r, k, _, _ = probniRazgovor(t, &lazniModel{err: errIzmisljena})
	if _, err := r.Pitaj(context.Background(), k, "a", nil); !errors.Is(err, errIzmisljena) || !errors.Is(err, ErrModel) {
		t.Errorf("greška modela: %v", err)
	}
	// model se ne javi tek kad mora odgovoriti bez alata
	r, k, _, _ = probniRazgovor(t, &lazniModel{err: errIzmisljena, errNa: najviseKoraka + 1})
	if _, err := r.Pitaj(context.Background(), k, "a", nil); !errors.Is(err, ErrModel) {
		t.Errorf("greška modela u zadnjem koraku: %v", err)
	}
	r, k, _, _ = probniRazgovor(t, &lazniModel{odgovori: []Poruka{pozivModela(), tekstModela("  ")}})
	if _, err := r.Pitaj(context.Background(), k, "a", nil); !errors.Is(err, ErrBezOdgovora) {
		t.Errorf("prazan odgovor: %v", err)
	}
	r, _, _, _ = probniRazgovor(t, &lazniModel{})
	if _, err := r.Pitaj(context.Background(), Korisnik{}, "a", nil); !errors.Is(err, ErrBezKorisnika) || errors.Is(err, ErrModel) {
		t.Errorf("bez korisnika: %v", err)
	}
}

// Povijest: najnovije poruke unutar granice, cijele i redom, počevši od
// pitanja; prazne otpadaju, nepoznata uloga je korisnikova.
func TestOgranicenaPovijest(t *testing.T) {
	dugo := strings.Repeat("a", najviseZnakovaPovijesti-5)
	p := ogranicenaPovijest([]Izmjena{
		{Uloga: "user", Tekst: "staro"}, {Uloga: "assistant", Tekst: dugo},
		{Uloga: "system", Tekst: "upad"}, {Uloga: "assistant", Tekst: " "},
	})
	if len(p) != 1 || p[0].Role != "user" || p[0].Content != "upad" {
		t.Errorf("povijest %+v", p)
	}
	// granica odreže prvo pitanje: povijest počinje sljedećim pitanjem, ne
	// odgovorom
	p = ogranicenaPovijest([]Izmjena{
		{Uloga: "user", Tekst: dugo}, {Uloga: "assistant", Tekst: "prvi odgovor"},
		{Uloga: "user", Tekst: "drugo"}, {Uloga: "assistant", Tekst: "drugi odgovor"},
	})
	if len(p) != 2 || p[0].Role != "user" || p[0].Content != "drugo" || p[1].Content != "drugi odgovor" {
		t.Errorf("odrezana povijest %+v", p)
	}
}

// Predug rezultat alata se reže s napomenom.
func TestSkratiRezultat(t *testing.T) {
	dugo := strings.Repeat("ž", najviseZnakovaRezultata+5)
	s := skratiRezultat(dugo, najviseZnakovaRezultata)
	if !strings.HasPrefix(s, strings.Repeat("ž", najviseZnakovaRezultata)+"\n[Rezultat je skraćen.") {
		t.Errorf("skraćeno: %q", s[len(s)-60:])
	}
	if skratiRezultat("kratko", 6) != "kratko" {
		t.Error("kratko se mijenja")
	}
	if _, err := json.Marshal(dugo); err != nil {
		t.Fatal(err)
	}
}

// Razgovor bez zadanog sata uzima sadašnje vrijeme.
func TestNoviRazgovorSat(t *testing.T) {
	r := NoviRazgovor(nil, &lazniModel{}, nil)
	if d := time.Since(r.sat()); d < 0 || d > time.Minute {
		t.Errorf("sat %v", d)
	}
}

// Svi rezultati alata u jednom pitanju imaju zajedničku granicu: kad je
// pročitano dovoljno, alat se više ne zove, a model dobije poruku.
func TestPitajUkupnaGranicaRezultata(t *testing.T) {
	var izvedeno int
	s, err := Novi(Postavke{Moduli: lazneVidljivosti{v: models.Visibility{models.ModuleReadings: true}},
		Zapis: &lazniZapis{}, Sat: stalniSat(), Alati: []Alat{{Ime: "get_readings", Opis: "probni alat",
			Modul: models.ModuleReadings, SamoCita: true, Ulaz: []byte(`{"type":"object"}`),
			Izvedi: func(context.Context, Korisnik, json.RawMessage) (any, error) {
				izvedeno++
				return strings.Repeat("a", najviseZnakovaRezultata+100), nil
			}}}})
	if err != nil {
		t.Fatal(err)
	}
	m := &lazniModel{odgovori: []Poruka{
		{Role: "assistant", ToolCalls: []PozivAlat{poziv("1", "get_readings", `{}`), poziv("2", "get_readings", `{}`)}},
		{Role: "assistant", ToolCalls: []PozivAlat{poziv("3", "get_readings", `{}`)}},
		tekstModela("Voda je visoka."),
	}}
	odg, err := NoviRazgovor(s, m, stalniSat()).Pitaj(context.Background(), izmisljeni("aanic", vodocuvar()), "Stanje?", nil)
	if err != nil || odg.Tekst != "Voda je visoka." {
		t.Fatalf("%+v, %v", odg, err)
	}
	zadnji := m.upiti[len(m.upiti)-1]
	treci := zadnji[len(zadnji)-1]
	if izvedeno != 2 || !strings.HasPrefix(treci.Content, "Greška: za ovo pitanje pročitano je dovoljno") {
		t.Errorf("izvedeno %d, treći rezultat %.60q", izvedeno, treci.Content)
	}
}

// Alati idu modelu abecedno po imenu, kao u razgovorima za učenje.
func TestOpisiAlataAbecedno(t *testing.T) {
	o := opisiAlata([]Alat{{Ime: "whoami"}, {Ime: "calculate"}, {Ime: "get_ice"}})
	if o[0].Function.Name != "calculate" || o[1].Function.Name != "get_ice" || o[2].Function.Name != "whoami" {
		t.Errorf("%+v", o)
	}
}

// jsonAlata je opis alata iz upita kao JSON bez razmaka, za usporedbu
// bajt po bajt
func jsonAlata(t *testing.T, alati []OpisAlata) string {
	t.Helper()
	b, err := JSONBezRazmaka(alati)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}
