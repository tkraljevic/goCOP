package svjeza

import (
	"database/sql"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"gocop/internal/arhiva"
	"gocop/internal/javnivodostaji"
)

// Svi brojevi u ovim provjerama su izmišljeni.

// prepoznavacZadani vraća zadane kvarove letve, kao prepoznavač lanca.
type prepoznavacZadani struct {
	kvarovi map[string][]KvarLetve
	greska  error
}

func (p *prepoznavacZadani) kvar(letva string, _, _ time.Time) ([]KvarLetve, error) {
	return p.kvarovi[letva], p.greska
}

// letvaSDvaIzvora: letva „proba” 20. 11. ima satna očitanja s HV-a od 0 do
// 23 h, s protokom, a od 12 do 14 h i s HydroViewa.
func letvaSDvaIzvora(t *testing.T) (*Ulagac, string) {
	t.Helper()
	u, koren := cvor(t)
	for h := range 24 {
		protok := 400.0 + float64(h)
		upisi(t, u, "proba", javnivodostaji.Podrijetlo, zg(2026, 11, 20, h), 300+h, nil, &protok, "")
		if h >= 12 && h <= 14 {
			upisi(t, u, "proba", javnivodostaji.PodrijetloHidroView, zg(2026, 11, 20, h).Add(time.Minute), 310+h, nil, nil, "")
		}
	}
	return u, koren
}

func popisPrograma(t *testing.T, koren string) []arhiva.KvarPrograma {
	t.Helper()
	p, err := arhiva.CitajKvarovePrograma(koren)
	if err != nil {
		t.Fatal(err)
	}
	return p
}

// izdana zapamti da je letva proba izdana 21. 11. u 5 h: paket nosi sve
// sate 20. 11.
func izdana(t *testing.T, u *Ulagac) {
	t.Helper()
	if err := Izdano(u.Baza, []string{"proba"}, 1, zg(2026, 11, 21, 5)); err != nil {
		t.Fatal(err)
	}
}

// velika javlja je li letvi zapamćena velika promjena, pa je briše.
func velika(t *testing.T, u *Ulagac, letva string) bool {
	t.Helper()
	var v int
	if err := u.Baza.QueryRow(`SELECT velika FROM svjeza_arhiva WHERE kljuc = ?`, letva).Scan(&v); err != nil {
		t.Fatal(err)
	}
	if _, err := u.Baza.Exec(`UPDATE svjeza_arhiva SET velika = 0`); err != nil {
		t.Fatal(err)
	}
	return v == 1
}

// Kvar koji je potvrdila susjedna letva upiše se za izvor čija su očitanja
// bila u kvaru, za vodostaj i protok, od pola sata prije prvog do pola sata
// nakon zadnjeg sata kvara. Kad ga prepoznavanje više ne vidi
// (prepoznat u 6 h, a u 7 h više ne), redak ostaje; dok traje, kraj mu se
// pomiče do zadnjeg sata u kvaru, a novi kvar dobije svoj redak. Velika je
// promjena samo kad se promijene već izdani sati (nalaz pregleda #1117).
func TestPopisKvarovaPotvrdjenih(t *testing.T) {
	u, koren := letvaSDvaIzvora(t)
	if _, err := u.Ulozi(zg(2026, 11, 21, 5), true, false); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(koren, "kvarovi-programa.csv")); !os.IsNotExist(err) {
		t.Fatalf("bez kvara i oznaka nastao je popis: %v", err)
	}
	izdana(t, u)
	velika(t, u, "proba")

	p := &prepoznavacZadani{kvarovi: map[string][]KvarLetve{"proba": {{Od: zg(2026, 11, 20, 12), Do: zg(2026, 11, 20, 13), Susjed: "susjed-1"}}}}
	u.Kvarovi = p.kvar
	iz, err := u.Ulozi(zg(2026, 11, 21, 6), true, false)
	if err != nil || !slices.Equal(iz.Kvarovi, []string{"proba"}) || !velika(t, u, "proba") {
		t.Fatalf("prvi kvar: %v %v", iz.Kvarovi, err)
	}
	popis := popisPrograma(t, koren)
	izvori := make([]string, 0, len(popis))
	for _, k := range popis {
		izvori = append(izvori, k.Izvor+"/"+k.Velicina)
		if !k.Od.Equal(zg(2026, 11, 20, 11).Add(30*time.Minute)) || k.Do == nil || !k.Do.Equal(zg(2026, 11, 20, 13).Add(29*time.Minute)) ||
			k.Razlog != arhiva.RazlogSusjed || k.Napomena != "potvrdila susjedna letva susjed-1" {
			t.Errorf("redak %+v", k)
		}
	}
	if want := []string{"geolux-uzivo/vodostaj", "hv-uzivo/protok", "hv-uzivo/vodostaj"}; !slices.Equal(izvori, want) {
		t.Errorf("nizovi u kvaru %v, želim %v", izvori, want)
	}

	// u 7 h prepoznavanje kvar više ne vidi: redak ostaje kakav jest
	p.kvarovi = nil
	if iz, err := u.Ulozi(zg(2026, 11, 21, 7), true, false); err != nil || len(iz.Kvarovi) != 0 || velika(t, u, "proba") {
		t.Errorf("kvar koji se više ne vidi: %v %v", iz.Kvarovi, err)
	}
	if n := len(popisPrograma(t, koren)); n != 3 {
		t.Errorf("nakon što se kvar više ne vidi u popisu je %d redaka, a treba 3", n)
	}

	// kvar traje dalje preko sati koji su izdani kao ispravni: kraj se
	// pomakne, a to je velika promjena
	p.kvarovi = map[string][]KvarLetve{"proba": {{Od: zg(2026, 11, 20, 13), Do: zg(2026, 11, 20, 18), Susjed: "susjed-2"}}}
	if iz, err := u.Ulozi(zg(2026, 11, 21, 8), true, false); err != nil || !slices.Equal(iz.Kvarovi, []string{"proba"}) || !velika(t, u, "proba") {
		t.Errorf("produljen kvar: %v %v", iz.Kvarovi, err)
	}
	popis = popisPrograma(t, koren)
	if len(popis) != 3 || !popis[2].Od.Equal(zg(2026, 11, 20, 11).Add(30*time.Minute)) || !popis[2].Do.Equal(zg(2026, 11, 20, 18).Add(29*time.Minute)) ||
		popis[2].Napomena != "potvrdila susjedna letva susjed-1" {
		t.Errorf("produljen kvar: %+v", popis)
	}

	// novi kvar istog dana dobije svoj redak, za HV vodostaj i protok
	p.kvarovi = map[string][]KvarLetve{"proba": {{Od: zg(2026, 11, 20, 21), Do: zg(2026, 11, 20, 23), Susjed: "susjed-1"}}}
	if iz, err := u.Ulozi(zg(2026, 11, 21, 9), true, false); err != nil || !slices.Equal(iz.Kvarovi, []string{"proba"}) || !velika(t, u, "proba") {
		t.Errorf("novi kvar: %v %v", iz.Kvarovi, err)
	}
	if n := len(popisPrograma(t, koren)); n != 5 {
		t.Errorf("s novim kvarom u popisu je %d redaka, a treba 5", n)
	}

	// prepoznavanje koje ne uspije javi grešku, a popis ostane
	p.greska = errors.New("nema susjeda")
	if _, err := u.Ulozi(zg(2026, 11, 21, 10), true, false); err == nil || !strings.Contains(err.Error(), "kvar letve proba") {
		t.Errorf("greška prepoznavanja: %v", err)
	}
	if n := len(popisPrograma(t, koren)); n != 5 {
		t.Errorf("nakon greške prepoznavanja u popisu je %d redaka, a treba 5", n)
	}

	// iduća noć: kvar traje dalje samo na sate 21. 11., koji još nisu
	// izdani: letva se gradi, ali to nije velika promjena
	p.greska = nil
	for h := range 4 {
		protok := 400.0 + float64(h)
		upisi(t, u, "proba", javnivodostaji.Podrijetlo, zg(2026, 11, 21, h), 300+h, nil, &protok, "")
	}
	p.kvarovi = map[string][]KvarLetve{"proba": {{Od: zg(2026, 11, 20, 23), Do: zg(2026, 11, 21, 2), Susjed: "susjed-1"}}}
	if iz, err := u.Ulozi(zg(2026, 11, 22, 5), true, false); err != nil || !slices.Equal(iz.Kvarovi, []string{"proba"}) || velika(t, u, "proba") {
		t.Errorf("kvar na nove sate: %v %v", iz.Kvarovi, err)
	}
	if popis := popisPrograma(t, koren); len(popis) != 5 || popis[4].Do == nil || !popis[4].Do.Equal(zg(2026, 11, 21, 2).Add(29*time.Minute)) {
		t.Errorf("kvar na nove sate: %+v", popis)
	}
}

// Ručna oznaka kvara upiše se za sve žive nizove vodostaja i protoka letve
// u stablu, i kad traje i kad je zatvorena. Obrisana oznaka nestane.
func TestPopisKvarovaOznake(t *testing.T) {
	u, koren := letvaSDvaIzvora(t)
	if _, err := u.Ulozi(zg(2026, 11, 21, 5), true, false); err != nil {
		t.Fatal(err)
	}
	izdana(t, u)
	velika(t, u, "proba")
	for _, o := range []struct {
		id, letva string
		od        time.Time
	}{{"o-1", "proba", zg(2026, 11, 20, 9).Add(17*time.Minute + 33*time.Second)}, {"o-2", "nema-je-u-stablu", zg(2026, 11, 20, 9)}} {
		if _, err := u.Baza.Exec(`INSERT INTO kvarovi_uredjaja (id, letva, od, razlog, created_at, updated_at)
			VALUES (?, ?, ?, 'uređaj stoji
na mjestu', datetime('now'), datetime('now'))`, o.id, o.letva, o.od.UTC()); err != nil {
			t.Fatal(err)
		}
	}
	iz, err := u.Ulozi(zg(2026, 11, 21, 6), true, false)
	if err != nil || !slices.Equal(iz.Kvarovi, []string{"proba"}) || !velika(t, u, "proba") {
		t.Fatalf("oznaka: %v %v", iz.Kvarovi, err)
	}
	popis := popisPrograma(t, koren)
	var izvori []string
	for _, k := range popis {
		izvori = append(izvori, k.Izvor+"/"+k.Velicina)
		if k.Letva != "proba" || !k.Od.Equal(zg(2026, 11, 20, 9).Add(17*time.Minute)) || k.Do != nil ||
			k.Razlog != arhiva.RazlogOznaka || k.Napomena != "uređaj stoji na mjestu" {
			t.Errorf("redak oznake %+v", k)
		}
	}
	if want := []string{"geolux-uzivo/vodostaj", "hv-uzivo/protok", "hv-uzivo/vodostaj"}; !slices.Equal(izvori, want) {
		t.Errorf("nizovi oznake %v, želim %v", izvori, want)
	}

	// isto stanje: popis se ne dira
	if iz, err := u.Ulozi(zg(2026, 11, 21, 7), true, false); err != nil || len(iz.Kvarovi) != 0 || velika(t, u, "proba") {
		t.Errorf("bez promjene: %v %v", iz.Kvarovi, err)
	}

	// uređaj je opet proradio: redak dobije kraj
	if _, err := u.Baza.Exec(`UPDATE kvarovi_uredjaja SET do_ = ? WHERE id = 'o-1'`, zg(2026, 11, 20, 15).UTC()); err != nil {
		t.Fatal(err)
	}
	if iz, err := u.Ulozi(zg(2026, 11, 21, 8), true, false); err != nil || !slices.Equal(iz.Kvarovi, []string{"proba"}) {
		t.Errorf("zatvorena oznaka: %v %v", iz.Kvarovi, err)
	}
	if popis := popisPrograma(t, koren); len(popis) != 3 || popis[0].Do == nil || !popis[0].Do.Equal(zg(2026, 11, 20, 15)) {
		t.Errorf("zatvorena oznaka: %+v", popis)
	}

	// kraj zatvorene oznake se skrati (zatvorila su je dva računala bez
	// veze): sati se vraćaju u arhivu, pa je to velika promjena
	velika(t, u, "proba")
	if _, err := u.Baza.Exec(`UPDATE kvarovi_uredjaja SET do_ = ? WHERE id = 'o-1'`, zg(2026, 11, 20, 11).UTC()); err != nil {
		t.Fatal(err)
	}
	if iz, err := u.Ulozi(zg(2026, 11, 21, 9), true, false); err != nil || !slices.Equal(iz.Kvarovi, []string{"proba"}) || !velika(t, u, "proba") {
		t.Errorf("skraćena oznaka: %v %v", iz.Kvarovi, err)
	}

	// pogrešno označeno: oznaka obrisana, retci nestanu
	if _, err := u.Baza.Exec(`DELETE FROM kvarovi_uredjaja`); err != nil {
		t.Fatal(err)
	}
	if iz, err := u.Ulozi(zg(2026, 11, 21, 9), true, false); err != nil || !slices.Equal(iz.Kvarovi, []string{"proba"}) {
		t.Errorf("obrisana oznaka: %v %v", iz.Kvarovi, err)
	}
	if popis := popisPrograma(t, koren); len(popis) != 0 {
		t.Errorf("nakon brisanja oznake u popisu je %+v", popis)
	}
}

// Preko pokvarenog popisa se ne piše, a ulaganje to javi.
func TestPokvarenPopisKvarovaPrograma(t *testing.T) {
	u, koren := letvaSDvaIzvora(t)
	put := filepath.Join(koren, "kvarovi-programa.csv")
	if err := os.WriteFile(put, []byte("glava\nproba;hv-uzivo\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	iz, err := u.Ulozi(zg(2026, 11, 21, 5), true, false)
	if err == nil || !strings.Contains(err.Error(), "popis kvarova programa") || len(iz.Letve) != 1 {
		t.Errorf("pokvaren popis: %+v %v", iz, err)
	}
	if b, err := os.ReadFile(put); err != nil || string(b) != "glava\nproba;hv-uzivo\n" {
		t.Errorf("pokvaren popis je prepisan: %q %v", b, err)
	}
	// bez tablice oznaka: greška, a popis ostaje
	if _, err := u.Baza.Exec(`DROP TABLE kvarovi_uredjaja`); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(put); err != nil {
		t.Fatal(err)
	}
	if _, err := u.Ulozi(zg(2026, 11, 21, 6), true, false); err == nil || !strings.Contains(err.Error(), "kvarovi_uredjaja") {
		t.Errorf("bez tablice oznaka: %v", err)
	}
}

// Redak bez devetog stupca i redak s razlogom koji program ne zna ostaju u
// popisu kakvi jesu, a ulaganje javi koliko ih je: inače bi se njihovi sati
// tiho vratili u arhivu. Nalaz pregleda #1117.
func TestRedakBezRazlogaOstaje(t *testing.T) {
	u, koren := letvaSDvaIzvora(t)
	put := filepath.Join(koren, "kvarovi-programa.csv")
	if err := os.WriteFile(put, []byte("glava\n"+
		"proba;hv-uzivo;vodostaj;2026-11-20 10:00;2026-11-20 11:00;;;dopisano rukom\n"+
		"proba;geolux-uzivo;vodostaj;2026-11-20 12:00;2026-11-20 13:00;;;novije računalo;buduci\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	for _, sat := range []int{5, 6} {
		if _, err := u.Ulozi(zg(2026, 11, 21, sat), true, false); err == nil || !strings.Contains(err.Error(), "bez razloga koji program zna ostaju kakvi jesu (2)") {
			t.Errorf("u %d h: %v", sat, err)
		}
		popis := popisPrograma(t, koren)
		if len(popis) != 2 || popis[0].Izvor != "geolux-uzivo" || popis[0].Razlog != "buduci" ||
			popis[1].Izvor != "hv-uzivo" || popis[1].Razlog != "" || popis[1].Napomena != "dopisano rukom" ||
			!popis[1].Od.Equal(zg(2026, 11, 20, 10)) || popis[1].Do == nil || !popis[1].Do.Equal(zg(2026, 11, 20, 11)) {
			t.Errorf("u %d h popis %+v", sat, popis)
		}
	}
}

// Kad se preneseni retci letve ne daju izračunati, ostaju stari preneseni
// retci te letve, a redak bez razloga koji program zna ne ulazi dvaput:
// njega čuva retciBezRazloga, pa bi se inače udvostručio svake noći.
func TestPreneseniKadSeNeDajuIzracunatiBezDvostrukih(t *testing.T) {
	od := zg(2026, 11, 20, 9)
	zivi := []arhiva.KvarPrograma{{Letva: "proba", Izvor: "hv-uzivo", Velicina: "vodostaj", Od: od, Razlog: arhiva.RazlogOznaka}}
	stari := []arhiva.KvarPrograma{
		{Letva: "proba", Izvor: "cop", Velicina: "vodostaj", Od: od, Razlog: arhiva.RazlogSusjed},
		{Letva: "proba", Izvor: "cop", Velicina: "vodostaj", Od: od, Razlog: "buduci"},
		{Letva: "proba", Izvor: "cop", Velicina: "vodostaj", Od: od},
		{Letva: "proba", Izvor: "hv-uzivo", Velicina: "vodostaj", Od: od, Razlog: arhiva.RazlogOznaka},
		{Letva: "druga", Izvor: "cop", Velicina: "vodostaj", Od: od, Razlog: arhiva.RazlogOznaka},
	}
	retci, err := (&Ulagac{Baza: praznaBaza(t)}).preneseni(zivi, stari)
	if err == nil || len(retci) != 1 || retci[0].Letva != "proba" || retci[0].Izvor != "cop" || retci[0].Razlog != arhiva.RazlogSusjed {
		t.Errorf("retci %+v, greška %v; želim samo stari preneseni redak letve", retci, err)
	}
}

// Upisani kvar bez kraja (dopisan rukom) ne produljuje se, nego novi kvar
// dobije svoj redak.
func TestProduljiBezKraja(t *testing.T) {
	do := zg(2026, 11, 20, 13)
	upisan := arhiva.KvarPrograma{Letva: "proba", Izvor: "hv-uzivo", Velicina: "vodostaj", Od: zg(2026, 11, 20, 12)}
	novi := arhiva.KvarPrograma{Letva: "proba", Izvor: "hv-uzivo", Velicina: "vodostaj", Od: zg(2026, 11, 20, 12), Do: &do}
	if r := produlji([]arhiva.KvarPrograma{upisan}, novi); len(r) != 2 {
		t.Errorf("kvar bez kraja produljen je: %+v", r)
	}
}

// Greške baze i stabla pri slaganju popisa javljaju se, a ne prešute.
func TestPopisKvarovaGreske(t *testing.T) {
	oznake := []string{`CREATE TABLE kvarovi_uredjaja (letva TEXT, od DATETIME, do_ DATETIME, razlog TEXT)`}
	kriva := praznaBaza(t, append(oznake, `INSERT INTO kvarovi_uredjaja VALUES ('proba', 'jučer', NULL, '')`,
		`INSERT INTO kvarovi_uredjaja VALUES ('druga', '2026-11-20 09:00:00', 'sutra', '')`)...)
	if oz, lose, err := (&Ulagac{Baza: kriva}).oznakeKvara(); err != nil || len(oz) != 0 || lose["proba"] == nil || lose["druga"] == nil {
		t.Errorf("oznake s nečitljivim vremenom: %v %v %v", oz, lose, err)
	}
	if _, _, err := (&Ulagac{Baza: praznaBaza(t, `CREATE TABLE kvarovi_uredjaja (letva TEXT, od DATETIME, do_ DATETIME, razlog TEXT)`,
		`INSERT INTO kvarovi_uredjaja VALUES (NULL, '2026-11-20 09:00:00', NULL, '')`)}).oznakeKvara(); err == nil {
		t.Error("oznaka bez letve prošla je")
	}
	do0 := zg(2026, 11, 20, 12)
	stara := arhiva.KvarPrograma{Letva: "proba", Izvor: "hv-uzivo", Velicina: "vodostaj", Od: zg(2026, 11, 20, 9), Do: &do0, Razlog: arhiva.RazlogOznaka}
	retci, err := (&Ulagac{Koren: filepath.Join(t.TempDir(), "nema")}).retciOznaka(
		map[string][]oznaka{"proba": {{letva: "proba", od: zg(2026, 11, 20, 9)}}}, nil, []arhiva.KvarPrograma{stara})
	if err == nil || len(retci) != 1 || !retci[0].Od.Equal(stara.Od) {
		t.Errorf("oznaka bez stabla: %+v %v", retci, err)
	}
	p := &prepoznavacZadani{kvarovi: map[string][]KvarLetve{"proba": {{Od: zg(2026, 11, 20, 1), Do: zg(2026, 11, 20, 2)}}}}
	if _, err := (&Ulagac{Baza: praznaBaza(t), Kvarovi: p.kvar}).potvrdjeniLetve("proba", zg(2026, 11, 21, 6)); err == nil {
		t.Error("kvar bez tablice očitanja prošao je")
	}
	do := zg(2026, 11, 20, 2)
	redak := []arhiva.KvarPrograma{{Letva: "proba", Izvor: "hv-uzivo", Velicina: "vodostaj", Od: zg(2026, 11, 20, 1), Do: &do}}
	evidencija := praznaBaza(t, `CREATE TABLE svjeza_arhiva (kljuc TEXT, ceka INTEGER, velika INTEGER, izdano INTEGER)`,
		fmt.Sprintf(`INSERT INTO svjeza_arhiva VALUES ('proba', 0, 0, %d)`, zg(2026, 11, 21, 5).Unix()))
	iz := &Ishod{}
	if err := (&Ulagac{Baza: evidencija, Koren: filepath.Join(t.TempDir(), "nema")}).zamijeniPopis(nil, redak, iz); err == nil ||
		!strings.Contains(err.Error(), "uzeta je velika promjena") || len(iz.Kvarovi) != 0 {
		t.Errorf("popis u stablo kojeg nema: %v %v", iz.Kvarovi, err)
	}
	var v int
	if err := evidencija.QueryRow(`SELECT velika FROM svjeza_arhiva`).Scan(&v); err != nil || v != 1 {
		t.Errorf("velika promjena nije zapamćena prije upisa: %d %v", v, err)
	}
	koren := t.TempDir()
	if err := (&Ulagac{Baza: praznaBaza(t), Koren: koren}).zamijeniPopis(nil, redak, &Ishod{}); err == nil {
		t.Error("velika promjena bez evidencije ulaganja prošla je bez greške")
	}
	bezCekanja := praznaBaza(t, `CREATE TABLE svjeza_arhiva (kljuc TEXT, izdano INTEGER)`,
		fmt.Sprintf(`INSERT INTO svjeza_arhiva VALUES ('proba', %d)`, zg(2026, 11, 21, 5).Unix()))
	if err := (&Ulagac{Baza: bezCekanja, Koren: filepath.Join(t.TempDir(), "nema")}).zamijeniPopis(nil, redak, &Ishod{}); err == nil ||
		strings.Contains(err.Error(), "uzeta je velika promjena") {
		t.Errorf("velika promjena koja se ne da zapamtiti: %v", err)
	}
	if _, err := os.Stat(filepath.Join(koren, "kvarovi-programa.csv")); !os.IsNotExist(err) {
		t.Errorf("popis je napisan iako velika promjena nije zapamćena: %v", err)
	}
	if a, b := zg(2026, 11, 20, 1), zg(2026, 11, 20, 2); !maxVrijeme(a, b).Equal(b) || !maxVrijeme(b, a).Equal(b) {
		t.Error("maxVrijeme ne daje kasnije vrijeme")
	}
}

// Redak živog izvora prenese se na uvezeni niz istog uređaja samo za sate s
// istom krivom vrijednošću; redak drugog živog izvora prenese se za svoje.
// Preneseni retci nastaju iznova svaki put: s uvezenim nizom nestanu i
// njegovi retci.
func TestPopisKvarovaPreneseni(t *testing.T) {
	u, koren := letvaSDvaIzvora(t)
	if _, err := u.Ulozi(zg(2026, 11, 21, 5), true, false); err != nil {
		t.Fatal(err)
	}
	izdana(t, u)
	velika(t, u, "proba")
	mape, err := filepath.Glob(filepath.Join(koren, "*", "proba"))
	if err != nil || len(mape) != 1 {
		t.Fatalf("mapa letve u stablu: %v %v", mape, err)
	}
	uvezeni := filepath.Join(mape[0], "proba_letva-hv_vodostaj_satni_2026.csv")
	if err := os.WriteFile(uvezeni, []byte("vrijeme;vodostaj_cm\n2026-11-20 12:00:00;312\n2026-11-20 13:00:00;323\n2026-11-20 14:00:00;520\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	p := &prepoznavacZadani{kvarovi: map[string][]KvarLetve{"proba": {{Od: zg(2026, 11, 20, 12), Do: zg(2026, 11, 20, 13), Susjed: "susjed-1"}}}}
	u.Kvarovi = p.kvar
	if _, err := u.Ulozi(zg(2026, 11, 21, 6), true, false); err != nil {
		t.Fatal(err)
	}
	prenesen := func(najmanje string) *arhiva.KvarPrograma {
		for _, k := range popisPrograma(t, koren) {
			if k.Izvor == "letva-hv" && arhiva.BrojUPopisu(k.Najmanje) == najmanje {
				return &k
			}
		}
		return nil
	}
	if k := prenesen("322"); k == nil || arhiva.BrojUPopisu(k.Najvise) != "324" || !k.Od.Equal(zg(2026, 11, 20, 13)) {
		t.Errorf("redak drugog živog izvora: %+v", k)
	}
	k := prenesen("311")
	if k == nil || arhiva.BrojUPopisu(k.Najvise) != "313" ||
		k.Susjed() != "susjed-1" || k.Do == nil || !k.Do.Equal(zg(2026, 11, 20, 12)) {
		t.Fatalf("prenesen redak %+v", k)
	}
	if n := len(popisPrograma(t, koren)); n != 5 {
		t.Errorf("u popisu je %d redaka: tri živa i dva prenesena", n)
	}
	velika(t, u, "proba")

	// prepoznavanje kvar više ne vidi: redak ostaje isti i nije promjena
	p.kvarovi = nil
	if iz, err := u.Ulozi(zg(2026, 11, 21, 7), true, false); err != nil || len(iz.Kvarovi) != 0 || prenesen("311") == nil {
		t.Errorf("isti preneseni redak: %v %v", iz.Kvarovi, err)
	}

	// uvezenog niza više nema: nema ni njegovih redaka, a ni zapisa koje bi
	// izdvajali, pa to nije velika promjena kvarova; popis se promijenio,
	// pa se letva gradi
	if err := os.Remove(uvezeni); err != nil {
		t.Fatal(err)
	}
	if iz, err := u.Ulozi(zg(2026, 11, 21, 8), true, false); err != nil || !slices.Equal(iz.Kvarovi, []string{"proba"}) || velika(t, u, "proba") ||
		prenesen("311") != nil || prenesen("322") != nil {
		t.Errorf("bez uvezenog niza: %v %v", iz.Kvarovi, err)
	}
}

// Kad se stablo ili umjerenje letve ne da pročitati, ostaju stari
// preneseni retci te letve, a greška se javi.
func TestPreneseniKadStabloNijeCitljivo(t *testing.T) {
	do := zg(2026, 11, 20, 13)
	dolje, gore := 311.0, 314.0
	zivi := []arhiva.KvarPrograma{{Letva: "proba", Izvor: "hv-uzivo", Velicina: "vodostaj", Od: zg(2026, 11, 20, 12), Do: &do, Razlog: arhiva.RazlogOznaka}}
	stari := append(slices.Clone(zivi),
		arhiva.KvarPrograma{Letva: "proba", Izvor: "letva-hv", Velicina: "vodostaj", Od: zg(2026, 11, 20, 12), Do: &do, Najmanje: &dolje, Najvise: &gore, Razlog: arhiva.RazlogOznaka},
		arhiva.KvarPrograma{Letva: "druga", Izvor: "letva-hv", Velicina: "vodostaj", Od: zg(2026, 11, 20, 12), Do: &do, Najmanje: &dolje, Najvise: &gore, Razlog: arhiva.RazlogOznaka})
	for ime, baza := range map[string]*sql.DB{
		"nečitljivo stablo":    praznaBaza(t, `CREATE TABLE stations (code TEXT, umjerenje_odsjecak REAL, umjerenje_nagib REAL)`),
		"nečitljivo umjerenje": praznaBaza(t),
	} {
		out, err := (&Ulagac{Baza: baza, Koren: filepath.Join(t.TempDir(), "nema")}).preneseni(zivi, stari)
		if err == nil || !strings.Contains(err.Error(), "letve proba") || len(out) != 1 || out[0].Letva != "proba" || out[0].Izvor != "letva-hv" {
			t.Errorf("%s: %+v %v", ime, out, err)
		}
	}
}

// zaglavljenaLetva: letva „proba” 20. 11. ima HV-ova očitanja koja od 6 h
// stoje zaglavljena, a u stablu uvezeni niz istog uređaja (letva-hv) s istim
// vrijednostima i ispravan drugi uređaj (geolux) koji je svaki sat za 20
// niže. Od 6 h stoji ručna oznaka kvara koja traje.
func zaglavljenaLetva(t *testing.T) (*Ulagac, string) {
	t.Helper()
	u, koren := cvor(t)
	var hv, geolux strings.Builder
	hv.WriteString("vrijeme;vodostaj_cm\n")
	geolux.WriteString("vrijeme;vodostaj_cm\n")
	for h := range 24 {
		cm := 340 + h
		if h >= 6 {
			cm = 350
		}
		upisi(t, u, "proba", javnivodostaji.Podrijetlo, zg(2026, 11, 20, h), cm, nil, nil, "")
		fmt.Fprintf(&hv, "2026-11-20 %02d:00:00;%d\n", h, cm)
		fmt.Fprintf(&geolux, "2026-11-20 %02d:00:00;%d\n", h, 280+h)
	}
	for izvor, b := range map[string]string{"letva-hv": hv.String(), "geolux": geolux.String()} {
		if err := os.WriteFile(filepath.Join(koren, "dunav", "proba", "proba_"+izvor+"_vodostaj_satni_2026.csv"), []byte(b), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := u.Baza.Exec(`INSERT INTO kvarovi_uredjaja (id, letva, od, razlog, created_at, updated_at)
		VALUES ('o-1', 'proba', ?, 'stoji', datetime('now'), datetime('now'))`, zg(2026, 11, 20, 6).UTC()); err != nil {
		t.Fatal(err)
	}
	return u, koren
}

// Odluke (19. 12. 2026.), nalaz pregleda #1110: uz oznaku za uređaj koji
// stoji zaglavljen uvezeni niz istog uređaja izgubi zaglavljene sate, a
// ispravan drugi uređaj ne izgubi nijedan. Dok uređaj stoji, izdani sati se
// ne mijenjaju: nova noć, ni novi odsječak istog niza, nije velika promjena.
func TestKvarZaglavljenogUredjaja(t *testing.T) {
	u, koren := zaglavljenaLetva(t)
	if _, err := u.Ulozi(zg(2026, 11, 21, 5), true, false); err != nil {
		t.Fatal(err)
	}
	izdana(t, u)
	velika(t, u, "proba")
	preneseni := func() []arhiva.KvarPrograma {
		return slices.DeleteFunc(popisPrograma(t, koren), func(k arhiva.KvarPrograma) bool { return k.Najmanje == nil })
	}
	p := preneseni()
	if len(p) != 1 || p[0].Izvor != "letva-hv" || !p[0].Od.Equal(zg(2026, 11, 20, 6)) || p[0].Do != nil ||
		arhiva.BrojUPopisu(p[0].Najmanje) != "349" || arhiva.BrojUPopisu(p[0].Najvise) != "351" {
		t.Fatalf("preneseni retci: %+v", p)
	}

	// iduća noć: uređaj i dalje stoji, a uvezeni niz ima jedan drukčiji sat
	upisi(t, u, "proba", javnivodostaji.Podrijetlo, zg(2026, 11, 21, 1), 350, nil, nil, "")
	upisi(t, u, "proba", javnivodostaji.Podrijetlo, zg(2026, 11, 21, 2), 350, nil, nil, "")
	dodatak := "2026-11-21 00:00:00;360\n2026-11-21 01:00:00;350\n2026-11-21 02:00:00;350\n"
	f, err := os.OpenFile(filepath.Join(koren, "dunav", "proba", "proba_letva-hv_vodostaj_satni_2026.csv"), os.O_APPEND|os.O_WRONLY, 0)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.WriteString(dodatak); err != nil {
		t.Fatal(err)
	}
	if err := f.Close(); err != nil {
		t.Fatal(err)
	}
	iz, err := u.Ulozi(zg(2026, 11, 22, 5), true, false)
	if err != nil || !slices.Equal(iz.Kvarovi, []string{"proba"}) || velika(t, u, "proba") {
		t.Errorf("zaglavljen uređaj iduću noć: %v %v", iz.Kvarovi, err)
	}
	if p := preneseni(); len(p) != 2 || p[0].Do == nil || p[1].Do != nil || !p[1].Od.Equal(zg(2026, 11, 21, 1)) {
		t.Errorf("preneseni retci iduću noć: %+v", p)
	}
}

// Umjerenje letve: uvezeni niz istog uređaja nosi vrijednost uređaja, a
// usporedi se sa živim izvorom tek preračunat na letvu. Niz drugog
// uređaja (DHMZ) usporedi se kakav jest.
func TestKvarUmjerenogUredjaja(t *testing.T) {
	u, koren := zaglavljenaLetva(t)
	if _, err := u.Baza.Exec(`UPDATE stations SET umjerenje_odsjecak = 10, umjerenje_nagib = 2 WHERE code = 'proba'`); err != nil {
		t.Fatal(err)
	}
	for izvor, cm := range map[string]int{"letva-hv": 2*350 + 10, "letva-dhmz": 350} {
		var b strings.Builder
		b.WriteString("vrijeme;vodostaj_cm\n")
		for h := 6; h < 24; h++ {
			fmt.Fprintf(&b, "2026-11-20 %02d:00:00;%d\n", h, cm)
		}
		if err := os.WriteFile(filepath.Join(koren, "dunav", "proba", "proba_"+izvor+"_vodostaj_satni_2026.csv"), []byte(b.String()), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := u.Ulozi(zg(2026, 11, 21, 5), true, false); err != nil {
		t.Fatal(err)
	}
	var p []arhiva.KvarPrograma
	for _, k := range popisPrograma(t, koren) {
		if k.Najmanje != nil {
			p = append(p, k)
		}
	}
	if len(p) != 2 || p[0].Izvor != "letva-dhmz" || arhiva.BrojUPopisu(p[0].Najmanje) != "349" ||
		p[1].Izvor != "letva-hv" || arhiva.BrojUPopisu(p[1].Najmanje) != "709" || arhiva.BrojUPopisu(p[1].Najvise) != "711" {
		t.Errorf("preneseni retci uz umjerenje: %+v", p)
	}
}

// Nalaz ponovnog pregleda #1117: umjerenje letve promijeni se (A→B) ili se
// makne (A→bez) dok oznaka traje. Uvezeni niz istog uređaja s današnjim
// umjerenjem više ne nosi istu krivu vrijednost, ali preneseni redak ostaje
// za izdane sate, pa se oni ne vraćaju u arhivu i nije velika promjena.
// Iduća noć ne mijenja ništa, a obrisana oznaka vraća sate.
func TestPreneseniUzPromjenuUmjerenja(t *testing.T) {
	for ime, promjena := range map[string]string{
		"A→B":   `UPDATE stations SET umjerenje_odsjecak = 20, umjerenje_nagib = 2 WHERE code = 'proba'`,
		"A→bez": `UPDATE stations SET umjerenje_odsjecak = NULL, umjerenje_nagib = NULL WHERE code = 'proba'`,
	} {
		t.Run(ime, func(t *testing.T) {
			u, koren := zaglavljenaLetva(t)
			if _, err := u.Baza.Exec(`UPDATE stations SET umjerenje_odsjecak = 10, umjerenje_nagib = 2 WHERE code = 'proba'`); err != nil {
				t.Fatal(err)
			}
			var b strings.Builder
			b.WriteString("vrijeme;vodostaj_cm\n")
			for h := 6; h < 24; h++ {
				fmt.Fprintf(&b, "2026-11-20 %02d:00:00;%d\n", h, 2*350+10)
			}
			if err := os.WriteFile(filepath.Join(koren, "dunav", "proba", "proba_letva-hv_vodostaj_satni_2026.csv"), []byte(b.String()), 0o644); err != nil {
				t.Fatal(err)
			}
			if _, err := u.Ulozi(zg(2026, 11, 21, 5), true, false); err != nil {
				t.Fatal(err)
			}
			izdana(t, u)
			velika(t, u, "proba")
			if _, err := u.Baza.Exec(promjena); err != nil {
				t.Fatal(err)
			}
			iz, err := u.Ulozi(zg(2026, 11, 21, 6), true, false)
			if err != nil || !slices.Equal(iz.Kvarovi, []string{"proba"}) || velika(t, u, "proba") {
				t.Errorf("promjena umjerenja: %v %v", iz.Kvarovi, err)
			}
			var p []arhiva.KvarPrograma
			for _, k := range popisPrograma(t, koren) {
				if k.Najmanje != nil {
					p = append(p, k)
				}
			}
			if len(p) != 1 || p[0].Izvor != "letva-hv" || arhiva.BrojUPopisu(p[0].Najmanje) != "709" || arhiva.BrojUPopisu(p[0].Najvise) != "711" ||
				!p[0].Od.Equal(zg(2026, 11, 20, 6)) || p[0].Do == nil || !p[0].Do.Equal(zg(2026, 11, 20, 23).Add(59*time.Minute)) {
				t.Errorf("preneseni retci nakon promjene umjerenja: %+v", p)
			}
			if iz, err := u.Ulozi(zg(2026, 11, 21, 7), true, false); err != nil || len(iz.Kvarovi) != 0 {
				t.Errorf("iduća noć: %v %v", iz.Kvarovi, err)
			}
			if _, err := u.Baza.Exec(`DELETE FROM kvarovi_uredjaja`); err != nil {
				t.Fatal(err)
			}
			if iz, err := u.Ulozi(zg(2026, 11, 21, 8), true, false); err != nil || !slices.Equal(iz.Kvarovi, []string{"proba"}) ||
				!velika(t, u, "proba") || len(popisPrograma(t, koren)) != 0 {
				t.Errorf("obrisana oznaka: %v %v %+v", iz.Kvarovi, err, popisPrograma(t, koren))
			}
		})
	}
}

// Stari preneseni redak ostaje samo kad počinje u izdanim satima, kad ga
// novi izračun ne pokriva i kad postoji redak živog izvora od kojeg je
// nastao; skraćen završi s izdanim satima ili s retkom živog izvora.
func TestDoKrajaIzdanih(t *testing.T) {
	do := zg(2026, 11, 20, 23).Add(59*time.Minute + 59*time.Second)
	dolje, gore := 709.0, 711.0
	stari := arhiva.KvarPrograma{Letva: "proba", Izvor: "letva-hv", Velicina: "vodostaj", Od: zg(2026, 11, 20, 6),
		Najmanje: &dolje, Najvise: &gore, Napomena: "stoji", Razlog: arhiva.RazlogOznaka}
	zivKraj := zg(2026, 11, 20, 18)
	ziv := arhiva.KvarPrograma{Letva: "proba", Izvor: "hv-uzivo", Velicina: "vodostaj", Od: zg(2026, 11, 20, 6), Do: &zivKraj,
		Napomena: "stoji", Razlog: arhiva.RazlogOznaka}
	if k, ok := doKrajaIzdanih(stari, do, []arhiva.KvarPrograma{ziv}); !ok || k.Do == nil || !k.Do.Equal(zivKraj) {
		t.Errorf("uz zatvoren redak živog izvora: %+v %v", k, ok)
	}
	drugi := ziv
	drugi.Napomena = "drugi razlog"
	if k, ok := doKrajaIzdanih(stari, do, []arhiva.KvarPrograma{drugi}); ok {
		t.Errorf("bez svog retka živog izvora ostao je %+v", k)
	}
	rano := zg(2026, 11, 20, 5)
	ziv.Od, ziv.Do = zg(2026, 11, 20, 4), &rano
	if k, ok := doKrajaIzdanih(stari, do, []arhiva.KvarPrograma{ziv}); ok {
		t.Errorf("redak živog izvora koji ne pokriva početak: %+v", k)
	}
	if prenesenUIzdanim(stari, "proba", zg(2026, 11, 20, 5)) || prenesenUIzdanim(stari, "druga", do) || !prenesenUIzdanim(stari, "proba", do) {
		t.Error("preneseni redak u izdanim satima")
	}
	nov := stari
	nov.Od = zg(2026, 11, 20, 3)
	if !pokriven(stari, []arhiva.KvarPrograma{nov}) || pokriven(stari, []arhiva.KvarPrograma{ziv}) {
		t.Error("novi redak istog niza koji pokriva početak")
	}
	// izdanoj letvi čije se stablo ne da pročitati ne ostaje ništa, nego se
	// greška vrati, pa preneseni zadrže stare retke
	u := &Ulagac{Baza: praznaBaza(t, `CREATE TABLE svjeza_arhiva (kljuc TEXT, ceka INTEGER, velika INTEGER, izdano INTEGER)`,
		fmt.Sprintf(`INSERT INTO svjeza_arhiva VALUES ('proba', 0, 0, %d)`, zg(2026, 11, 21, 5).Unix())), Koren: filepath.Join(t.TempDir(), "nema")}
	if k, err := u.zadrzaniPreneseni("proba", nil, []arhiva.KvarPrograma{stari}, nil); err == nil || k != nil {
		t.Errorf("nečitljivo stablo: %+v %v", k, err)
	}
}

// Oznaka koja se ne da pročitati ne zaustavlja popis ostalih letvi: njezina
// letva zadrži stare retke, a greška se javi.
func TestNecitljivaOznakaNeZaustavljaOstale(t *testing.T) {
	u, koren := zaglavljenaLetva(t)
	if _, err := u.Baza.Exec(`INSERT INTO kvarovi_uredjaja (id, letva, od, razlog, created_at, updated_at)
		VALUES ('o-2', 'bez-mape', 'jučer', '', datetime('now'), datetime('now'))`); err != nil {
		t.Fatal(err)
	}
	_, err := u.Ulozi(zg(2026, 11, 21, 5), true, false)
	if err == nil || !strings.Contains(err.Error(), "oznaka letve bez-mape") {
		t.Errorf("nečitljiva oznaka: %v", err)
	}
	if n := len(popisPrograma(t, koren)); n != 2 {
		t.Errorf("u popisu je %d redaka, a trebaju oznaka i preneseni redak letve proba", n)
	}
}

// Letva čiji se retci nisu promijenili ne gleda se i ne gradi se, i kad se
// drugoj letvi popis promijenio.
func TestVelikePromjeneSamoPromijenjenih(t *testing.T) {
	r := func(letva string, od int) arhiva.KvarPrograma {
		return arhiva.KvarPrograma{Letva: letva, Izvor: "hv-uzivo", Velicina: "vodostaj", Od: zg(2026, 11, 20, od), Razlog: arhiva.RazlogOznaka}
	}
	u := &Ulagac{Baza: praznaBaza(t, `CREATE TABLE svjeza_arhiva (kljuc TEXT, ceka INTEGER, velika INTEGER, izdano INTEGER)`,
		fmt.Sprintf(`INSERT INTO svjeza_arhiva VALUES ('proba', 0, 0, %d)`, zg(2026, 11, 21, 5).Unix())), Koren: t.TempDir()}
	velike := func(stari, novi []arhiva.KvarPrograma) ([]string, []string, error, error) {
		s, n := retciPoLetvi(stari), retciPoLetvi(novi)
		promijenjene := promijenjeneLetve(s, n)
		v, greske, err := u.velikePromjene(s, n, promijenjene)
		return promijenjene, v, greske, err
	}
	promijenjene, v, greske, err := velike([]arhiva.KvarPrograma{r("druga", 6), r("proba", 6)}, []arhiva.KvarPrograma{r("druga", 6), r("proba", 7)})
	if err != nil || greske != nil || len(v) != 0 || !slices.Equal(promijenjene, []string{"proba"}) {
		t.Errorf("promijenjene %v, velike %v, greške %v %v", promijenjene, v, greske, err)
	}
	// letva koja još nije izdana dobije veliku promjenu uz svaku promjenu popisa
	promijenjene, v, greske, err = velike(nil, []arhiva.KvarPrograma{r("nova", 6)})
	if err != nil || greske != nil || !slices.Equal(v, []string{"nova"}) || !slices.Equal(promijenjene, []string{"nova"}) {
		t.Errorf("neizdana letva: velike %v, greške %v %v", v, greske, err)
	}
}

// Nalaz pregleda #1117: prenesenom retku oznake koja traje mijenjaju se
// početak i raspon dok uređaj zanosi. Popis se tada upiše iznova i letva se
// gradi iste noći, iako to nije velika promjena (nalaz ponovnog pregleda
// #1117: izdana letva kojoj ništa nije uloženo inače se ne bi izgradila);
// isti popis se ne piše.
func TestUpisPrenesenogRetka(t *testing.T) {
	r := func(od int, dolje, gore float64) arhiva.KvarPrograma {
		return arhiva.KvarPrograma{Letva: "proba", Izvor: "letva-hv", Velicina: "vodostaj", Od: zg(2026, 11, 20, od),
			Najmanje: &dolje, Najvise: &gore, Napomena: "oznaka", Razlog: arhiva.RazlogOznaka}
	}
	koren := t.TempDir()
	u := &Ulagac{Baza: praznaBaza(t, `CREATE TABLE svjeza_arhiva (kljuc TEXT, ceka INTEGER, velika INTEGER, izdano INTEGER)`,
		fmt.Sprintf(`INSERT INTO svjeza_arhiva VALUES ('proba', 0, 0, %d)`, zg(2026, 11, 21, 5).Unix())), Koren: koren}
	stari := []arhiva.KvarPrograma{r(6, 349, 351)}
	for ime, novi := range map[string]arhiva.KvarPrograma{"raspon": r(6, 349, 356), "početak": r(7, 349, 351)} {
		iz := &Ishod{}
		if err := u.zamijeniPopis(stari, []arhiva.KvarPrograma{novi}, iz); err != nil || !slices.Equal(iz.Kvarovi, []string{"proba"}) || velika(t, u, "proba") {
			t.Errorf("%s: %v %v", ime, iz.Kvarovi, err)
		}
		if p := popisPrograma(t, koren); len(p) != 1 || !p[0].IstiUPopisu(novi) {
			t.Errorf("%s: u popisu je %+v, a izračun je %+v", ime, p, novi)
		}
	}
	if err := os.Remove(filepath.Join(koren, "kvarovi-programa.csv")); err != nil {
		t.Fatal(err)
	}
	if err := u.zamijeniPopis(stari, []arhiva.KvarPrograma{r(6, 349, 351)}, &Ishod{}); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(koren, "kvarovi-programa.csv")); !os.IsNotExist(err) {
		t.Errorf("isti popis je napisan iznova: %v", err)
	}
	var v int
	if err := u.Baza.QueryRow(`SELECT velika FROM svjeza_arhiva`).Scan(&v); err != nil || v != 0 {
		t.Errorf("novi početak ili raspon prenesenog retka zapamćen je kao velika promjena: %d %v", v, err)
	}
}
