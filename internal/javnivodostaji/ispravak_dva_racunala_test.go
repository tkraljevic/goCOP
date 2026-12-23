package javnivodostaji

import (
	"context"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"gocop/internal/db"
	"gocop/internal/ledger"
	"gocop/internal/models"
	"gocop/internal/repository"
)

// racunalo je jedno računalo mreže s knjigom i očitanjima.
type racunalo struct {
	*preuzimanjeUBazu
	knjiga *ledger.Recorder
}

// drugoRacunalo je računalo koje letvu i očitanja ima samo iz razmjene.
func drugoRacunalo(t *testing.T, st *models.Station) racunalo {
	t.Helper()
	baza, err := db.BazaIzPredloska(filepath.Join(t.TempDir(), "drugo.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { baza.Close() })
	rec := ledger.New(baza, "cvor-d")
	ocitanja := repository.NewReadingRepository(baza, rec)
	return racunalo{&preuzimanjeUBazu{baza: baza, ocitanja: ocitanja, u: NoviUvoznik(repository.NewJavniSpremiste(baza, ocitanja), nil), st: st}, rec}
}

// posalji šalje drugom računalu verzije koje mu nedostaju, kao razmjena, i
// vraća koliko ih je bilo.
func (r racunalo) posalji(t *testing.T, drugo racunalo) int {
	t.Helper()
	ctx := context.Background()
	granica, err := drugo.knjiga.Frontier(ctx)
	if err != nil {
		t.Fatal(err)
	}
	verzije, err := r.knjiga.Delta(ctx, granica, func(string) bool { return true }, 0)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := drugo.knjiga.Apply(ctx, verzije); err != nil {
		t.Fatal(err)
	}
	if err := repository.ApplyVersions(ctx, drugo.baza, drugo.knjiga, verzije); err != nil {
		t.Fatal(err)
	}
	return len(verzije)
}

// Vodostaje preuzima jedno računalo, a ručna očitanja upisuje i briše drugo.
// Kad se obriše ručno koje je potvrdilo ispravak, ispravak skida samo
// računalo koje preuzima, jednom: sljedeći krugovi preuzimanja i razmjene ne
// stvaraju nijednu novu verziju.
func TestObrisanoRucnoNaDrugomRacunalu(t *testing.T) {
	const krug = 60
	ctx := context.Background()
	preuzima := racunalo{novoPreuzimanjeUBazu(t), nil}
	preuzima.knjiga = ledger.New(preuzima.baza, "cvor-p")
	upisuje := drugoRacunalo(t, preuzima.st)
	razmijeni := func() int { return preuzima.posalji(t, upisuje) + upisuje.posalji(t, preuzima) }
	obaPokazuju := func(kad string, htio []int) {
		t.Helper()
		for ime, r := range map[string]racunalo{"preuzima": preuzima, "upisuje": upisuje} {
			if got := r.ispravciPo(t, 0, krug); !slices.Equal(got, htio) {
				t.Errorf("%s, računalo koje %s: ispravci %v, želim %v", kad, ime, got, htio)
			}
		}
	}

	preuzima.upisiUredjaj(t, 0, krug, stalno(355), stalno(0))
	razmijeni()
	upisuje.upisiRucno(t, 12, 312)
	upisuje.upisiRucno(t, 36, 313)
	razmijeni()
	preuzima.ispravakNovih(t, krug, 355)
	razmijeni()
	obaPokazuju("prije brisanja", []int{0, -42})

	if err := upisuje.ocitanja.Delete(ctx, upisuje.rucnoU(t, 36).ID); err != nil {
		t.Fatal(err)
	}
	razmijeni()
	if got := preuzima.ispravakNovih(t, krug, 355); got != 0 {
		t.Errorf("poslije brisanja: ispravak %d, želim 0", got)
	}
	const izmijenjeno = krug - 37 // ispravljena očitanja poslije drugog ručnog, svako jednom
	if n := razmijeni(); n != izmijenjeno {
		t.Errorf("poslije brisanja razmijenjeno %d verzija, želim %d", n, izmijenjeno)
	}
	obaPokazuju("poslije brisanja", []int{0})
	for i := range 3 {
		preuzima.ispravakNovih(t, krug, 355)
		if n := razmijeni(); n != 0 {
			t.Errorf("krug %d: %d novih verzija, a ništa se nije promijenilo", i+1, n)
		}
	}
	// Gumb Preuzmi radi i na računalu koje inače ne preuzima; ono dobije isti
	// ispravak, pa ni tada nema novih verzija.
	upisuje.ispravakNovih(t, krug, 355)
	if n := razmijeni(); n != 0 {
		t.Errorf("poslije preuzimanja gumbom: %d novih verzija", n)
	}
	if n := upisuje.broj(t, `SELECT COUNT(*) FROM record_versions WHERE node_id = 'cvor-d' AND entity = 'readings' AND json_extract(payload, '$.source') = ?`,
		models.ReadingSourceImport); n != 0 {
		t.Errorf("računalo koje ne preuzima napisalo je %d verzija očitanja uređaja", n)
	}
}

// Vodostaje preuzimaju oba računala, a kvar od 24. do 48. sata prepoznalo je
// samo jedno. Dva ručna iz kvara zato samo na drugom daju ispravak −100, a
// dva poslije kvara na oba potvrde −42. Računalo koje kvar vidi uskladi sate
// oko kojih se oba slažu i kad je u rasponu ručno iz kvara, a ostale ne dira,
// pa poslije prvog kruga nema novih verzija.
func TestPrepoznatKvarVidiJednoRacunalo(t *testing.T) {
	const krug = 100
	vidi := racunalo{novoPreuzimanjeUBazu(t), nil}
	vidi.knjiga = ledger.New(vidi.baza, "cvor-p")
	vidi.u.Kvarovi = func(context.Context, string, time.Time, time.Time) (models.RazdobljaKvara, error) {
		return kvarOd(24, 48), nil
	}
	neVidi := drugoRacunalo(t, vidi.st)
	razmijeni := func() int { return vidi.posalji(t, neVidi) + neVidi.posalji(t, vidi) }

	vidi.upisiUredjaj(t, 0, krug, stalno(355), stalno(0))
	for h, cm := range map[int]int{30: 255, 40: 255, 60: 313, 84: 313} {
		vidi.upisiRucno(t, h, cm)
	}
	razmijeni()
	if got := vidi.ispravakNovih(t, krug, 355); got != -42 {
		t.Errorf("ispravak novih %d, želim -42", got)
	}
	if prije, poslije := vidi.ispravciPo(t, 0, 84), vidi.ispravciPo(t, 85, krug); !slices.Equal(prije, []int{0}) || !slices.Equal(poslije, []int{-42}) {
		t.Errorf("usklađeno: do zadnjeg ručnog %v, poslije %v", prije, poslije)
	}
	neVidi.ispravakNovih(t, krug, 355)
	razmijeni()
	for i := range 3 {
		vidi.ispravakNovih(t, krug, 355)
		n := razmijeni()
		neVidi.ispravakNovih(t, krug, 355)
		if n += razmijeni(); n != 0 {
			t.Errorf("krug %d: %d novih verzija, a ništa se nije promijenilo", i+1, n)
		}
	}
}
