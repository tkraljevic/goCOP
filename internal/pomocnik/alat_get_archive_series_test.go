package pomocnik

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"gocop/internal/ledger"
	"gocop/internal/models"
	"gocop/internal/repository"
)

// probnaArhiva je privremena arhiva vodostaja s izmišljenim nizovima, čitana
// pravim čitačem (repository.OpenArhiva)
type probnaArhiva struct {
	t   *testing.T
	put string
	db  *sql.DB
}

func novaProbnaArhiva(t *testing.T) *probnaArhiva {
	t.Helper()
	a := &probnaArhiva{t: t, put: filepath.Join(t.TempDir(), "vodostaji.db")}
	db, err := sql.Open("sqlite", a.put)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	a.db = db
	a.izvedi(`CREATE TABLE nizovi (id INTEGER PRIMARY KEY, sliv TEXT NOT NULL DEFAULT 'ravna',
			letva TEXT NOT NULL, izvor TEXT NOT NULL, velicina TEXT NOT NULL, vrsta TEXT NOT NULL,
			od TEXT NOT NULL DEFAULT '', do_ TEXT NOT NULL DEFAULT '', zapisa INTEGER NOT NULL DEFAULT 0);
		CREATE TABLE ocitanja (niz INTEGER NOT NULL, vrijeme INTEGER NOT NULL, vrijednost REAL NOT NULL,
			PRIMARY KEY (niz, vrijeme)) WITHOUT ROWID;
		CREATE TABLE spoj (letva TEXT NOT NULL, velicina TEXT NOT NULL, korak TEXT NOT NULL,
			vrijeme INTEGER NOT NULL, vrijednost REAL NOT NULL, izvor TEXT NOT NULL,
			vrsta TEXT NOT NULL, tocnost REAL NOT NULL DEFAULT 0,
			PRIMARY KEY (letva, velicina, korak, vrijeme)) WITHOUT ROWID;`)
	return a
}

func (a *probnaArhiva) izvedi(upit string, x ...any) {
	a.t.Helper()
	if _, err := a.db.Exec(upit, x...); err != nil {
		a.t.Fatal(err)
	}
}

// dnevni upisuje dnevne vrijednosti od dana, zaredom, u ponoć UTC-a kao
// prava arhiva
func (a *probnaArhiva) dnevni(letva, velicina, izvor, vrsta, od string, v ...float64) {
	a.t.Helper()
	d, err := time.Parse(time.DateOnly, od)
	if err != nil {
		a.t.Fatal(err)
	}
	for i, x := range v {
		a.izvedi(`INSERT INTO spoj (letva, velicina, korak, vrijeme, vrijednost, izvor, vrsta) VALUES (?,?,'dnevni',?,?,?,?)`,
			letva, velicina, d.AddDate(0, 0, i).Unix(), x, izvor, vrsta)
	}
}

// satni upisuje satne vrijednosti vodostaja od trenutka, zaredom
func (a *probnaArhiva) satni(letva, izvor string, od time.Time, v ...float64) {
	a.t.Helper()
	for i, x := range v {
		a.izvedi(`INSERT INTO spoj (letva, velicina, korak, vrijeme, vrijednost, izvor, vrsta) VALUES (?,'vodostaj','satni',?,?,?,'trenutna')`,
			letva, od.Add(time.Duration(i)*time.Hour).Unix(), x, izvor)
	}
}

// kvar upisuje sate vodostaja koje je arhiva izdvojila kao kvar
func (a *probnaArhiva) kvar(letva, izvor string, od time.Time, sati int) {
	a.t.Helper()
	a.izvedi(`INSERT OR IGNORE INTO nizovi (id, letva, izvor, velicina, vrsta) VALUES (1, ?, ?, 'vodostaj', 'satni')`, letva, izvor+"-kvar")
	for i := range sati {
		a.izvedi(`INSERT INTO ocitanja (niz, vrijeme, vrijednost) VALUES (1, ?, 999)`, od.Add(time.Duration(i)*time.Hour).Unix())
	}
}

func (a *probnaArhiva) otvori() *repository.ArhivaRepository {
	a.t.Helper()
	r, err := repository.OpenArhiva(a.put)
	if err != nil {
		a.t.Fatal(err)
	}
	a.t.Cleanup(func() { r.Close() })
	return r
}

// lazneOznake su zadane ručne oznake kvara
type lazneOznake struct {
	oznake []models.KvarUredjaja
	greska error
}

func (l lazneOznake) ZaLetvu(context.Context, string) ([]models.KvarUredjaja, error) {
	return l.oznake, l.greska
}

// servisNiza je servis s alatima povijesti nad zadanom arhivom
func (o *okolinaOcitanja) servisNiza(t *testing.T, a NizoviArhive, oznake OznakeKvara) *Servis {
	t.Helper()
	s, err := Novi(Postavke{Moduli: o.moduli, Zapis: NoviZapisPoziva(o.baza),
		Alati: AlatiPovijesti(IzvoriPovijesti{Letve: o.letve, Arhiva: func() NizoviArhive { return a }, Oznake: oznake})})
	if err != nil {
		t.Fatal(err)
	}
	return s
}

// nizProbe zove get_archive_series kao vodočuvar
func nizProbe(t *testing.T, s *Servis, ulaz string) OdgovorNiza {
	t.Helper()
	return pozovi[OdgovorNiza](t, s, izmisljeni("aanic", vodocuvar()), "get_archive_series", ulaz)
}

// vrijednostiNiza je values odgovora kao JSON, s redom ključeva
func vrijednostiNiza(t *testing.T, o OdgovorNiza) string {
	t.Helper()
	b, err := json.Marshal(o.Values)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func jednako(t *testing.T, sto string, je, zelim any) {
	t.Helper()
	if fmt.Sprint(je) != fmt.Sprint(zelim) {
		t.Errorf("%s:\n je    %v\n želim %v", sto, je, zelim)
	}
}

func sadrzi(t *testing.T, sto, tekst string, dijelovi ...string) {
	t.Helper()
	for _, d := range dijelovi {
		if !strings.Contains(tekst, d) {
			t.Errorf("%s: nema „%s” u „%s”", sto, d, tekst)
		}
	}
}

// Dnevni niz: datum je naš dan i uz pomak sata, promjena izvora vidi se u
// sources i uz vrijednost, a rupa i krajnosti su izračunate.
func TestArhivaDnevniNiz(t *testing.T) {
	o, a := novaOkolinaOcitanja(t), novaProbnaArhiva(t)
	a.dnevni("p-ravnica", "vodostaj", "his2000", "srednjak", "2013-03-29", 101, 102.4, 103, 109)
	a.dnevni("p-ravnica", "vodostaj", "cop", "jutarnji", "2013-04-02", 109)
	a.dnevni("p-ravnica", "vodostaj", "his2000", "srednjak", "2013-04-05", 95)
	a.dnevni("p-ravnica", "vodostaj", "preracun-hq", "srednjak", "2013-04-06", 96)
	a.dnevni("p-ravnica", "vodostaj", "cop-rucno", "jutarnji", "2013-04-07", 97)
	a.satni("p-ravnica", "his2000", dan(2013, 3, 29), 100)
	n := nizProbe(t, o.servisNiza(t, a.otvori(), nil), `{"station":"Ravnica","from":"2013-03-30","to":"2013-04-07"}`)
	jednako(t, "vrijednosti", vrijednostiNiza(t, n), `{"2013-03-30":"102","2013-03-31":"103","2013-04-01":"109",`+
		`"2013-04-02":"109 [2]","2013-04-05":"95","2013-04-06":"96 [3]","2013-04-07":"97 [4]"}`)
	jednako(t, "sažetak", *n.Summary, SazetakNiza{7, VrijednostNiza{"109", "2013-04-01"}, VrijednostNiza{"95", "2013-04-05"}})
	jednako(t, "rupe", n.Gaps, []RupaNiza{{"2013-04-03", "2013-04-04", 2}})
	jednako(t, "izvori", n.Sources, []IzvorNiza{
		{"bez oznake", "DHMZ, ovjereno", "dnevni srednjak", "izmjereno", 4, "2013-03-30", "2013-04-05"},
		{"[2]", "COP Osijek, odabrana jutarnja vrijednost", "jutarnje očitanje", "izmjereno", 1, "2013-04-02", "2013-04-02"},
		{"[3]", "preračunato iz krivulje protoka", "dnevni srednjak", "preračunato", 1, "2013-04-06", "2013-04-06"},
		{"[4]", "očitanje s letve upisano u programu", "jutarnje očitanje", "ručno", 1, "2013-04-07", "2013-04-07"}})
	jednako(t, "glava", []any{n.Station.Code, n.Quantity, n.Unit, n.Step, n.From, n.To, n.Archive},
		[]any{"p-ravnica", "vodostaj", "cm", "daily", "2013-03-30", "2013-04-07", RazdobljeNiza{"2013-03-29", "2013-04-07"}})
	jednako(t, "stranica", n.Page, "/stations/"+o.ravnica.ID.String()+"/historijat")
	sadrzi(t, "napomena", n.Note, "Dnevna vrijednost nije vrh dana", "step=hourly")

	jedan := nizProbe(t, o.servisNiza(t, a.otvori(), nil), `{"station":"p-ravnica","from":"2013-03-31"}`)
	jednako(t, "samo jedan dan", vrijednostiNiza(t, jedan), `{"2013-03-31":"103"}`)
}

// Satni niz na dane pomaka sata: u proljeće dan ima 23 sata i nema rupe, a u
// jesen se 2 sata ponovi s oznakom računanja vremena.
func TestArhivaSatniPomakSata(t *testing.T) {
	o, a := novaOkolinaOcitanja(t), novaProbnaArhiva(t)
	sati := func(n int) []float64 { return slices.Repeat([]float64{200}, n) }
	a.satni("p-ravnica", "his2000", dan(2013, 3, 31), sati(23)...)
	a.satni("p-ravnica", "his2000", dan(2013, 10, 27), append([]float64{200, 200, 201, 202, 203}, sati(20)...)...)
	s := o.servisNiza(t, a.otvori(), nil)

	n := nizProbe(t, s, `{"station":"p-ravnica","from":"2013-03-31","step":"hourly"}`)
	jednako(t, "proljeće", []any{n.Summary.Count, len(n.Gaps), len(n.Values)}, []any{23, 0, 1})
	sadrzi(t, "proljeće", vrijednostiNiza(t, n), `"01":"200","03":"200"`, `"23":"200"}}`)

	n = nizProbe(t, s, `{"station":"p-ravnica","from":"2013-10-27","step":"hourly"}`)
	jednako(t, "jesen", []any{n.Summary.Count, len(n.Gaps)}, []any{25, 0})
	sadrzi(t, "jesen", vrijednostiNiza(t, n), `{"2013-10-27":{"00":"200","01":"200","02 ljetno":"201","02 zimsko":"202","03":"203"`)
	jednako(t, "najviši", n.Summary.Highest, VrijednostNiza{"203", "2013-10-27T03:00:00+01:00"})
}

// Satne rupe po punim satima; očitanje izvan punog sata pripada najbližem i
// nosi minute. Na prvom i zadnjem danu niza rupa počinje i završava
// vrijednošću, a unutar niza ponoćima.
func TestArhivaSatneRupe(t *testing.T) {
	o, a := novaOkolinaOcitanja(t), novaProbnaArhiva(t)
	prvi := dan(2013, 6, 10)
	a.satni("p-ravnica", "letva-hv", prvi.Add(20*time.Hour), 300, 301)
	a.satni("p-ravnica", "letva-hv", prvi.Add(22*time.Hour+10*time.Minute), 302)
	a.satni("p-ravnica", "letva-hv", prvi.Add(48*time.Hour), 310)
	a.satni("p-ravnica", "letva-hv", prvi.Add(53*time.Hour), 311)
	s := o.servisNiza(t, a.otvori(), nil)
	n := nizProbe(t, s, `{"station":"p-ravnica","from":"2013-06-01","to":"2013-06-12","step":"hourly"}`)
	jednako(t, "rupe", n.Gaps, []RupaNiza{{"2013-06-10T23:00:00+02:00", "2013-06-11T23:00:00+02:00", 25},
		{"2013-06-12T01:00:00+02:00", "2013-06-12T04:00:00+02:00", 4}})
	jednako(t, "vrijednosti", vrijednostiNiza(t, n), `{"2013-06-10":{"20":"300","21":"301","22:10":"302"},"2013-06-12":{"00":"310","05":"311"}}`)
	jednako(t, "izvor", n.Sources[0].Kind, "vrijednost u tom satu")
	sadrzi(t, "napomena", n.Note, "Niz u arhivi počinje 10. 6. 2013.")

	// dan bez ijedne vrijednosti unutar niza cijeli je rupa
	n = nizProbe(t, s, `{"station":"p-ravnica","from":"2013-06-11","step":"hourly"}`)
	jednako(t, "prazan dan", n.Gaps, []RupaNiza{{"2013-06-11T00:00:00+02:00", "2013-06-11T23:00:00+02:00", 24}})
	jednako(t, "prazan dan", []any{n.Summary, len(n.Values), len(n.Sources)}, []any{(*SazetakNiza)(nil), 0, 0})
	sadrzi(t, "prazan dan", n.Note, "U arhivi za to razdoblje nema vrijednosti.")
}

// Vrijednosti u kvaru ne ulaze ni u niz ni u krajnosti: broje se sati koje je
// arhiva izdvojila i vrijednosti živog izvora pod ručnom oznakom koju arhiva
// još nije obradila. Ručno očitanje i ovjereni niz pod oznakom ostaju.
func TestArhivaKvar(t *testing.T) {
	o, a := novaOkolinaOcitanja(t), novaProbnaArhiva(t)
	d := dan(2025, 11, 1)
	a.satni("p-ravnica", "hv-uzivo", d, 200, 201, 202, 999, 998)
	a.satni("p-ravnica", "cop-rucno", d.Add(5*time.Hour), 205)
	a.satni("p-ravnica", "hv-uzivo-ispravljeno", d.Add(6*time.Hour), 997)
	a.satni("p-ravnica", "hv-uzivo", d.Add(9*time.Hour), 206)
	a.kvar("p-ravnica", "hv-uzivo", d.Add(7*time.Hour), 2)
	a.satni("p-ravnica", "hv-uzivo-ispravljeno", d.Add(10*time.Hour), 206)
	a.dnevni("p-ravnica", "vodostaj", "hv-uzivo", "srednjak", "2025-11-01", 204, 990, 991, 207)
	a.dnevni("p-ravnica", "vodostaj", "his2000", "srednjak", "2025-11-05", 208)
	oznaka := func(od time.Time, do *time.Time) lazneOznake {
		return lazneOznake{oznake: []models.KvarUredjaja{{Letva: "p-ravnica", Od: od, Do: do}}}
	}
	kraj := d.Add(8 * time.Hour)
	s := o.servisNiza(t, a.otvori(), oznaka(d.Add(3*time.Hour), &kraj))
	n := nizProbe(t, s, `{"station":"p-ravnica","from":"2025-11-01","step":"hourly"}`)
	jednako(t, "satni", vrijednostiNiza(t, n), `{"2025-11-01":{"00":"200","01":"201","02":"202","05":"205 [2]","09":"206","10":"206 [3]"}}`)
	jednako(t, "ispravljeno", n.Sources[2].Origin, "ispravljeno po ručnom očitanju")
	jednako(t, "satni", []any{n.FaultHours, n.FaultDays, n.Summary.Highest.Value}, []any{5, 0, "206"})
	sadrzi(t, "satni", n.Note, "Vrijednosti mjernog uređaja u kvaru nisu u nizu (sati: 5)")

	// 1. 11. arhiva je izdvojila sate, pa mu srednjak vrijedi; 2. i 3. 11.
	// nije, a 5. 11. je ovjeren
	kraj = dan(2025, 11, 3).Add(12 * time.Hour)
	s = o.servisNiza(t, a.otvori(), oznaka(d.Add(3*time.Hour), &kraj))
	n = nizProbe(t, s, `{"station":"p-ravnica","from":"2025-11-01","to":"2025-11-05"}`)
	jednako(t, "dnevni", vrijednostiNiza(t, n), `{"2025-11-01":"204","2025-11-04":"207","2025-11-05":"208 [2]"}`)
	jednako(t, "dnevni", []any{n.FaultHours, n.FaultDays, n.Gaps}, []any{2, 2, []RupaNiza{{"2025-11-02", "2025-11-03", 2}}})
	sadrzi(t, "dnevni", n.Note, "operater označio kvar mjernog uređaja (dana: 2)")

	// uređaj je još u kvaru
	s = o.servisNiza(t, a.otvori(), oznaka(dan(2025, 11, 3), nil))
	n = nizProbe(t, s, `{"station":"p-ravnica","from":"2025-11-03","to":"2025-11-05"}`)
	jednako(t, "otvorena oznaka", vrijednostiNiza(t, n), `{"2025-11-05":"208"}`)

	// kvar na prvom danu niza je rupa, a dani prije početka niza nisu
	a.dnevni("p-tiho", "vodostaj", "hv-uzivo", "srednjak", "2025-11-02", 995, 210)
	kraj = dan(2025, 11, 2).Add(20 * time.Hour)
	s = o.servisNiza(t, a.otvori(), oznaka(dan(2025, 11, 2), &kraj))
	for do, vrijednosti := range map[string]string{"2025-11-02": "{}", "2025-11-03": `{"2025-11-03":"210"}`} {
		n = nizProbe(t, s, fmt.Sprintf(`{"station":"p-tiho","from":"2025-10-20","to":%q}`, do))
		jednako(t, "kvar prvog dana, do "+do, n.Gaps, []RupaNiza{{"2025-11-02", "2025-11-02", 1}})
		jednako(t, "kvar prvog dana, do "+do, vrijednostiNiza(t, n), vrijednosti)
	}
}

// Kota vode akumulacije je u metrima, kao drugdje u programu, a protok
// zaokružen istim pravilom.
func TestArhivaKotaIProtok(t *testing.T) {
	o, a := novaOkolinaOcitanja(t), novaProbnaArhiva(t)
	o.letva(t, repository.NewStationRepository(o.baza, ledger.New(o.baza, "cvor-p")), models.Station{Code: "gvb-proba", Name: "Jezero", KotaNM: true}, "")
	a.dnevni("gvb-proba", "kota", "proba", "srednjak", "2013-06-10", 11250, 11307)
	a.dnevni("p-ravnica", "protok", "preracun-cop", "dnevni", "2013-06-10", 1234.4, 9.87, 0.456)
	s := o.servisNiza(t, a.otvori(), nil)
	n := nizProbe(t, s, `{"station":"gvb-proba","from":"2013-06-10","to":"2013-06-11"}`)
	jednako(t, "kota", []any{n.Quantity, n.Unit, vrijednostiNiza(t, n), n.Summary.Highest.Value},
		[]any{"kota vode", "m n. J. m.", `{"2013-06-10":"112,50","2013-06-11":"113,07"}`, "113,07"})
	n = nizProbe(t, s, `{"station":"p-ravnica","from":"2013-06-10","to":"2013-06-12","quantity":"flow"}`)
	jednako(t, "protok", []any{n.Quantity, n.Unit, vrijednostiNiza(t, n), n.Sources[0].Origin},
		[]any{"protok", "m³/s", `{"2013-06-10":"1234","2013-06-11":"9,9","2013-06-12":"0,46"}`, "ručno, preračunato"})
}

// Dugo razdoblje: odgovor stane u granicu razgovora, sažetak vrijedi za sve,
// a napomena daje poziv za nastavak. Nastavcima se dobije cijeli niz, bez
// ponavljanja i bez rupe. summary_only daje samo sažetak.
func TestArhivaSkracenIspis(t *testing.T) {
	o, a := novaOkolinaOcitanja(t), novaProbnaArhiva(t)
	const dana = 1500
	v := make([]float64, dana)
	for i := range v {
		v[i] = 100 + float64(i%300)
	}
	a.dnevni("p-ravnica", "vodostaj", "his2000", "srednjak", "2010-01-01", v...)
	a.izvedi(`DELETE FROM spoj WHERE (vrijeme / 86400) % 70 = 0`)
	ukupno := 0
	if err := a.db.QueryRow(`SELECT count(*) FROM spoj`).Scan(&ukupno); err != nil {
		t.Fatal(err)
	}
	s := o.servisNiza(t, a.otvori(), nil)
	od, procitano, zadnji := "2010-01-01", 0, ""
	for poziva := 0; od != ""; poziva++ {
		if poziva > 10 {
			t.Fatal("nastavak ne završava")
		}
		n := nizProbe(t, s, fmt.Sprintf(`{"station":"p-ravnica","from":%q,"to":"2014-12-31"}`, od))
		if z := znakova(n); z > NajviseZnakovaSazetog || len(n.Values) == 0 || n.Values[0].kljuc <= zadnji {
			t.Fatalf("od %s: %d znakova, %d dana, prvi %v", od, z, len(n.Values), n.Values[0])
		}
		if poziva == 0 {
			jednako(t, "sažetak svega", n.Summary.Count, ukupno)
			jednako(t, "ispisanih rupa", len(n.Gaps), najviseRupa)
			sadrzi(t, "napomena", n.Note, fmt.Sprintf("od %d dana s vrijednostima", ukupno), "Rupa je ukupno 2", "a u gaps je prvih 15",
				"Zadnjih 90 dana daje get_readings")
		}
		procitano += len(n.Values)
		zadnji = n.Values[len(n.Values)-1].kljuc
		_, od, _ = strings.Cut(n.Note, "from=")
		od, _, _ = strings.Cut(od, " ")
	}
	jednako(t, "pročitano nastavcima", procitano, ukupno)

	n := nizProbe(t, s, `{"station":"p-ravnica","from":"2010-01-01","to":"2014-12-31","summary_only":true}`)
	jednako(t, "samo sažetak", []any{len(n.Values), n.Summary.Count, len(n.Sources)}, []any{0, ukupno, 1})
	if strings.Contains(n.Note, "Prikazano") {
		t.Errorf("samo sažetak: %q", n.Note)
	}
}

// Razdoblje izvan niza: nema vrijednosti ni rupa, a napomena kaže što arhiva
// pokriva.
func TestArhivaIzvanNiza(t *testing.T) {
	o, a := novaOkolinaOcitanja(t), novaProbnaArhiva(t)
	a.dnevni("p-ravnica", "vodostaj", "his2000", "srednjak", "2013-06-10", 300, 301)
	s := o.servisNiza(t, a.otvori(), nil)
	for ulaz, zelim := range map[string]string{
		`{"station":"p-ravnica","from":"2012-01-01","to":"2012-01-31"}`: "Niz u arhivi počinje 10. 6. 2013.",
		`{"station":"p-ravnica","from":"2014-01-01","to":"2014-01-31"}`: "Niz u arhivi završava 11. 6. 2013.",
	} {
		n := nizProbe(t, s, ulaz)
		jednako(t, ulaz, []any{len(n.Values), len(n.Gaps), n.Summary == nil}, []any{0, 0, true})
		sadrzi(t, ulaz, n.Note, "nema vrijednosti", zelim)
	}
}

// Krivi upit dobije poruku što promijeniti, a letva bez niza što arhiva ima.
func TestArhivaPorukeUpita(t *testing.T) {
	o, a := novaOkolinaOcitanja(t), novaProbnaArhiva(t)
	a.dnevni("p-ravnica", "vodostaj", "his2000", "srednjak", "2013-06-10", 300)
	a.satni("p-brdo", "his2000", dan(2013, 6, 10), 300)
	s, k := o.servisNiza(t, a.otvori(), nil), izmisljeni("aanic", vodocuvar())
	for ulaz, zelim := range map[string]string{
		`{"station":"p-ravnica"}`:                                                    "Nedostaje obavezni parametar from",
		`{"station":"p-ravnica","from":"lani"}`:                                      "nije u obliku",
		`{"station":"p-ravnica","from":"2013-06-10","to":"sutra"}`:                   "nije u obliku",
		`{"station":"p-ravnica","from":"2013-06-10","to":"2013-06-01"}`:              "prije početka",
		`{"station":"p-ravnica","from":"2013-06-10","step":"satni"}`:                 "Parametar step je daily ili hourly",
		`{"station":"p-ravnica","from":"2013-06-10","quantity":"protok"}`:            "Parametar quantity je level ili flow",
		`{"station":"p-ravnica","from":"2013-06-10","limit":5}`:                      "Parametar limit ne postoji",
		`{"station":"p-brdo","from":"2013-06-01","to":"2013-07-02","step":"hourly"}`: "najviše 31 dan, a traženo je 32 dana",
		`{"station":"p-ravnica","from":"1950-01-01","to":"2013-06-10"}`:              "najviše 50 godina",
		`{"station":"p-ravnica","from":"2013-06-10","step":"hourly"}`:                "samo po danima. Pozovi ponovno sa step=daily",
		`{"station":"p-brdo","from":"2013-06-10"}`:                                   "samo po satima. Pozovi ponovno sa step=hourly",
		`{"station":"p-ravnica","from":"2013-06-10","quantity":"flow"}`:              "nema niz: protok. Ima: vodostaj (dnevni, od 10. 6. 2013. do 10. 6. 2013.)",
		`{"station":"p-tiho","from":"2013-06-10"}`:                                   "nema nijedan niz letve Tiho",
		`{"station":"nema-je","from":"2013-06-10"}`:                                  "nema-je",
	} {
		_, err := s.Pozovi(context.Background(), k, "get_archive_series", json.RawMessage(ulaz), "test")
		if err == nil || !strings.Contains(err.Error(), zelim) {
			t.Errorf("%s: %v, želim „%s”", ulaz, err, zelim)
		}
	}
	// točno 31 dan prolazi, i preko pomaka sata
	nizProbe(t, s, `{"station":"p-brdo","from":"2013-10-01","to":"2013-10-31","step":"hourly"}`)
}

// Računalo bez arhive ne vraća prazan niz nego poruku, i bez izvora i kad
// arhiva još nije otvorena.
func TestArhivaNijeOtvorena(t *testing.T) {
	o, k := novaOkolinaOcitanja(t), izmisljeni("aanic", vodocuvar())
	for _, s := range []*Servis{o.servisNiza(t, nil, nil), o.servisPovijesti(t, &laznaPovijest{})} {
		_, err := s.Pozovi(context.Background(), k, "get_archive_series", json.RawMessage(`{"station":"p-ravnica","from":"2013-06-10"}`), "test")
		if err == nil || !strings.Contains(err.Error(), "arhiva vodostaja nije otvorena") || !strings.Contains(err.Error(), "ne znači da podataka nema") {
			t.Errorf("bez arhive: %v", err)
		}
	}
}

// neispravnaArhiva vraća grešku u zadanom čitanju
type neispravnaArhiva struct {
	*repository.ArhivaRepository
	gdje string
}

func (n neispravnaArhiva) greska(gdje string) error {
	if n.gdje == gdje {
		return errIzmisljena
	}
	return nil
}

func (n neispravnaArhiva) SpojDoseziZapamceni(ctx context.Context, letva string) ([]models.SpojDoseg, error) {
	d, err := n.ArhivaRepository.SpojDoseziZapamceni(ctx, letva)
	return d, errors.Join(err, n.greska("dosezi"))
}

func (n neispravnaArhiva) SpojRaspon(ctx context.Context, letva, velicina, korak string, od, do time.Time, granica, odmak int, poredak string) ([]models.SpojenaVrijednost, error) {
	v, err := n.ArhivaRepository.SpojRaspon(ctx, letva, velicina, korak, od, do, granica, odmak, poredak)
	return v, errors.Join(err, n.greska("raspon"))
}

func (n neispravnaArhiva) SatiIzdvojeniVelicine(ctx context.Context, letva, velicina string, od, do time.Time) ([]repository.IzdvojenSat, error) {
	s, err := n.ArhivaRepository.SatiIzdvojeniVelicine(ctx, letva, velicina, od, do)
	return s, errors.Join(err, n.greska("kvar"))
}

// Greška čitanja dođe do odgovora kao greška računala, a ne kao prazan niz
// ni kao niz u kojem kvar nije provjeren.
func TestArhivaGreskaCitanja(t *testing.T) {
	o, a, k := novaOkolinaOcitanja(t), novaProbnaArhiva(t), izmisljeni("aanic", vodocuvar())
	a.dnevni("p-ravnica", "vodostaj", "his2000", "srednjak", "2013-06-10", 300)
	const ulaz = `{"station":"p-ravnica","from":"2013-06-10"}`
	r := a.otvori()
	for _, gdje := range []string{"dosezi", "raspon", "kvar"} {
		greskaAlata(t, o.servisNiza(t, neispravnaArhiva{r, gdje}, nil), k, "get_archive_series", ulaz, errIzmisljena)
	}
	greskaAlata(t, o.servisNiza(t, r, lazneOznake{greska: errIzmisljena}), k, "get_archive_series", ulaz, errIzmisljena)
}

// Alat dobiva tko ima Očitanja, kao i ostale alate o letvama
func TestArhivaPravaKaoOcitanja(t *testing.T) {
	a := alatGetArchiveSeries(IzvoriPovijesti{})
	if ocitanja := alatGetReadings(IzvoriOcitanja{}); a.Modul != ocitanja.Modul || !a.SamoCita {
		t.Errorf("prava: modul %v, samo čita %v", a.Modul, a.SamoCita)
	}
}
