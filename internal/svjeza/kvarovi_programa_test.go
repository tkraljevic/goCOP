package svjeza

import (
	"errors"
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
// pomiče do zadnjeg sata u kvaru, a novi kvar dobije svoj redak.
func TestPopisKvarovaPotvrdjenih(t *testing.T) {
	u, koren := letvaSDvaIzvora(t)
	if _, err := u.Ulozi(zg(2026, 11, 21, 5), true, false); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(koren, "kvarovi-programa.csv")); !os.IsNotExist(err) {
		t.Fatalf("bez kvara i oznaka nastao je popis: %v", err)
	}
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

	// kvar traje dalje: kraj se pomakne, a to nije velika promjena
	p.kvarovi = map[string][]KvarLetve{"proba": {{Od: zg(2026, 11, 20, 13), Do: zg(2026, 11, 20, 18), Susjed: "susjed-2"}}}
	if iz, err := u.Ulozi(zg(2026, 11, 21, 8), true, false); err != nil || len(iz.Kvarovi) != 0 || velika(t, u, "proba") {
		t.Errorf("produljen kvar: %v %v", iz.Kvarovi, err)
	}
	popis = popisPrograma(t, koren)
	if len(popis) != 3 || !popis[2].Od.Equal(zg(2026, 11, 20, 11).Add(30*time.Minute)) || !popis[2].Do.Equal(zg(2026, 11, 20, 18).Add(29*time.Minute)) ||
		popis[2].Napomena != "potvrdila susjedna letva susjed-1" {
		t.Errorf("produljen kvar: %+v", popis)
	}

	// novi kvar istog dana dobije svoj redak, za HV vodostaj i protok
	p.kvarovi = map[string][]KvarLetve{"proba": {{Od: zg(2026, 11, 20, 21), Do: zg(2026, 11, 20, 22), Susjed: "susjed-1"}}}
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
}

// Ručna oznaka kvara upiše se za sve žive nizove vodostaja i protoka letve
// u stablu, i kad traje i kad je zatvorena. Obrisana oznaka nestane.
func TestPopisKvarovaOznake(t *testing.T) {
	u, koren := letvaSDvaIzvora(t)
	if _, err := u.Ulozi(zg(2026, 11, 21, 5), true, false); err != nil {
		t.Fatal(err)
	}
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
	kriva := praznaBaza(t, append(oznake, `INSERT INTO kvarovi_uredjaja VALUES ('proba', 'jučer', NULL, '')`)...)
	if _, err := (&Ulagac{Baza: kriva}).oznakeKvara(); err == nil {
		t.Error("oznaka s nečitljivim vremenom prošla je")
	}
	dobra := praznaBaza(t, append(oznake, `INSERT INTO kvarovi_uredjaja VALUES ('proba', '2026-11-20 09:00:00', NULL, '')`)...)
	if _, err := (&Ulagac{Baza: dobra, Koren: filepath.Join(t.TempDir(), "nema")}).retciOznaka(); err == nil {
		t.Error("oznaka bez stabla prošla je")
	}
	p := &prepoznavacZadani{kvarovi: map[string][]KvarLetve{"proba": {{Od: zg(2026, 11, 20, 1), Do: zg(2026, 11, 20, 2)}}}}
	if _, err := (&Ulagac{Baza: praznaBaza(t), Kvarovi: p.kvar}).potvrdjeniLetve("proba", zg(2026, 11, 21, 6)); err == nil {
		t.Error("kvar bez tablice očitanja prošao je")
	}
	do := zg(2026, 11, 20, 2)
	redak := []arhiva.KvarPrograma{{Letva: "proba", Izvor: "hv-uzivo", Velicina: "vodostaj", Od: zg(2026, 11, 20, 1), Do: &do}}
	evidencija := praznaBaza(t, `CREATE TABLE svjeza_arhiva (kljuc TEXT, ceka INTEGER, velika INTEGER)`,
		`INSERT INTO svjeza_arhiva VALUES ('proba', 0, 0)`)
	iz := &Ishod{}
	if err := (&Ulagac{Baza: evidencija, Koren: filepath.Join(t.TempDir(), "nema")}).zamijeniPopis(nil, redak, iz); err == nil || len(iz.Kvarovi) != 0 {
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
	if _, err := os.Stat(filepath.Join(koren, "kvarovi-programa.csv")); !os.IsNotExist(err) {
		t.Errorf("popis je napisan iako velika promjena nije zapamćena: %v", err)
	}
	if a, b := zg(2026, 11, 20, 1), zg(2026, 11, 20, 2); !maxVrijeme(a, b).Equal(b) || !maxVrijeme(b, a).Equal(b) {
		t.Error("maxVrijeme ne daje kasnije vrijeme")
	}
}
