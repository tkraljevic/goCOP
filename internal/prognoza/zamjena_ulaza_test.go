package prognoza

import (
	"context"
	"errors"
	"math"
	"slices"
	"strings"
	"testing"
	"time"

	"gocop/internal/models"
)

// pravacZamjene je krivulja Q = 100·H + 50 (H u metrima), kao
// dodajPravcuKrivulju: protok je vodostaj u cm + 50.
func pravacZamjene() []models.HQKrivulja {
	return []models.HQKrivulja{{VrijediOd: "1970-01-01", Odsjecci: []models.HQOdsjecak{
		{OdCm: 0, DoCm: 500, Oblik: models.OblikPolinom, P2: 100, P3: 50},
	}}}
}

// probnaZamjena: nizvodna letva dva sata kasnije i dvije uzvodne koje
// zajedno nose protok letve, sat i tri sata ranije.
var probnaZamjena = ZamjenaUlaza{Nacini: [][]DioZamjene{
	{{Letva: "dolje", Zastoj: -2}},
	{{Letva: "gore-1", Zastoj: 1}, {Letva: "gore-2", Zastoj: 3}},
}, Tocnost: 9}

// razinaZamjene je izmišljena razina letve koja se mijenja svaki sat.
func razinaZamjene(t int64) float64 { return float64(100 + (t%24)*2) }

// protociZamjene: nizvodna nosi 7 m³/s više od letve, uzvodne zajedno 4
// manje; sve do sada.
func protociZamjene(sada int64) map[string]Niz {
	dolje, g1, g2 := map[int64]float64{}, map[int64]float64{}, map[int64]float64{}
	for s := int64(0); s <= sada; s++ {
		dolje[s] = razinaZamjene(s-2) + 50 + 7
		g1[s] = (razinaZamjene(s+1) + 50) / 2
		g2[s] = (razinaZamjene(s+3)+50)/2 - 4
	}
	return map[string]Niz{"dolje": NoviNiz(dolje), "gore-1": NoviNiz(g1), "gore-2": NoviNiz(g2)}
}

func letvaZamjene(od, do int64, bez ...int64) Niz {
	v := map[int64]float64{}
	for t := od; t <= do; t++ {
		if !slices.Contains(bez, t) {
			v[t] = razinaZamjene(t)
		}
	}
	return NoviNiz(v)
}

// Rupa koja traje: svaki način dobije razliku iz 24 sata prije rupe, pa je
// prosjek točan; zadnja dva sata, kojih nizvodna još nema, daju uzvodne.
func TestZamijeniRupuKojaTraje(t *testing.T) {
	sada := int64(140)
	letva := letvaZamjene(0, 79)
	n, rupe := Zamijeni(letva, probnaZamjena, protociZamjene(sada), pravacZamjene(), 0, sada)
	for s := int64(0); s <= sada; s++ {
		if v, ima := n.U(s); !ima || math.Abs(v-razinaZamjene(s)) > 0.5 {
			t.Fatalf("sat %d: %v %v, želim %v", s, v, ima, razinaZamjene(s))
		}
	}
	if len(rupe) != 1 || rupe[0].Zadnje != 79 || rupe[0].Sljedece != 0 || rupe[0].Sati != 61 || rupe[0].Do != sada ||
		rupe[0].Tocnost != 9 || len(rupe[0].Iz) != 3 || rupe[0].Iz[0] != (Susjed{Letva: "dolje", Zastoj: -2}) {
		t.Errorf("rupe: %+v", rupe)
	}
	if v, _ := letva.U(100); v != 0 {
		t.Error("izmjereni niz je promijenjen")
	}
	if opis := OpisRekonstrukcije(rupe); !strings.Contains(opis, "61 h izračunato je iz kretanja vode letvi dolje 2 h nizvodno, gore-1 1 h uzvodno i gore-2 3 h uzvodno") ||
		!strings.Contains(opis, "±9 cm") {
		t.Errorf("napomena: %q", opis)
	}
}

// Kratku rupu niz premosti sam; dulja od RekonstrukcijaOd popuni se, a
// zna se i prvo mjerenje poslije nje.
func TestZamijeniSamoDuguRupu(t *testing.T) {
	sada := int64(140)
	var kratka []int64
	for s := int64(100); s <= 110; s++ {
		kratka = append(kratka, s)
	}
	letva := letvaZamjene(0, sada, kratka...)
	if n, rupe := Zamijeni(letva, probnaZamjena, protociZamjene(sada), pravacZamjene(), 0, sada); len(rupe) != 0 || len(n.Sati) != len(letva.Sati) {
		t.Errorf("kratka rupa: %+v", rupe)
	}
	for s := int64(111); s <= 115; s++ {
		kratka = append(kratka, s)
	}
	letva = letvaZamjene(0, sada, kratka...)
	n, rupe := Zamijeni(letva, probnaZamjena, protociZamjene(sada), pravacZamjene(), 0, sada)
	if len(rupe) != 1 || rupe[0].Zadnje != 99 || rupe[0].Sljedece != 116 || rupe[0].Sati != 16 {
		t.Fatalf("duga rupa: %+v", rupe)
	}
	if v, _ := n.U(105); math.Abs(v-razinaZamjene(105)) > 0.5 {
		t.Errorf("sat 105 = %v", v)
	}
	if !strings.Contains(OpisRekonstrukcije(rupe), "nema (16 h), a vodostaj je izračunat iz letvi dolje 2 h nizvodno") {
		t.Errorf("napomena: %q", OpisRekonstrukcije(rupe))
	}
}

// Bez mjerenja prije rupe nema razlike, pa je sat prosjek načina kakvi
// jesu; način bez protoka ne sudjeluje.
func TestZamijeniBezRazlikeIBezDijela(t *testing.T) {
	sada := int64(60)
	n, rupe := Zamijeni(Niz{}, probnaZamjena, protociZamjene(sada), pravacZamjene(), 30, sada)
	if v, _ := n.U(40); len(rupe) != 1 || math.Abs(v-(razinaZamjene(40)+1.5)) > 0.5 {
		t.Errorf("bez razlike: %v, %+v", v, rupe)
	}
	protoci := protociZamjene(sada)
	delete(protoci, "gore-2")
	n, rupe = Zamijeni(letvaZamjene(0, 29), probnaZamjena, protoci, pravacZamjene(), 0, sada)
	if v, _ := n.U(40); len(rupe) != 1 || len(rupe[0].Iz) != 1 || math.Abs(v-razinaZamjene(40)) > 0.5 {
		t.Errorf("bez dijela: %v, %+v", v, rupe)
	}
	if _, ima := n.U(sada); ima {
		t.Error("sat koji nijedan način ne može dati je popunjen")
	}
	if _, rupe := Zamijeni(letvaZamjene(0, 29), probnaZamjena, nil, pravacZamjene(), 0, sada); len(rupe) != 0 {
		t.Errorf("bez ijednog protoka: %+v", rupe)
	}
	if _, rupe := Zamijeni(letvaZamjene(0, 29), probnaZamjena, protociZamjene(sada), nil, 0, sada); len(rupe) != 0 {
		t.Errorf("bez krivulje letve: %+v", rupe)
	}
}

// Napomena ostaje četiri dana nakon rupe; starija se ne bilježi, a bez baze
// letva ostaje kakva jest.
func TestZamjenaStaraRupaIBezBaze(t *testing.T) {
	zam := zamjeneDnevnog{izbor: map[string]Izbor{}, rupe: map[string][]RekonstruiranaRupa{}}
	sada := int64(1000)
	zam.zabiljezi("x", []RekonstruiranaRupa{{Zadnje: 10, Do: sada - RekonstrukcijaNapomena - 1, Sati: 20}}, sada)
	if len(zam.rupe) != 0 || len(zam.izbor) != 0 {
		t.Errorf("stara rupa: %+v", zam)
	}
	postavi(t, &ZamjeneUlaza, map[string]ZamjenaUlaza{"x": probnaZamjena})
	o := &Osvjezivac{Arhiva: arhivaKrivulja(t)}
	otkazan, odustani := context.WithCancel(context.Background())
	odustani()
	n := letvaZamjene(0, 29)
	if out := o.uzZamjenu(otkazan, "x", n, time.Unix(0, 0), 60, zam); len(out.Sati) != len(n.Sati) || len(zam.rupe) != 0 {
		t.Errorf("bez baze: %d sati, %+v", len(out.Sati), zam.rupe)
	}
}

// Letva sa zamjenom je karika satnog lanca (sidro dnevnog modela ne smije
// pokazati zamijenjeni sat) i nema rekonstrukciju (napomene bi se prekrile).
func TestZamjeneUlazaSuKarikeLanca(t *testing.T) {
	karike := map[string]bool{}
	for _, tok := range Tokovi {
		for _, r := range tok.Racuni {
			karike[r.Letva] = true
		}
	}
	for letva, z := range ZamjeneUlaza {
		karika := karike[letva]
		if _, ima := Rekonstrukcije[letva]; !karika || ima || len(z.Nacini) == 0 || z.Tocnost <= 0 {
			t.Errorf("%s: karika %v, rekonstrukcija %v, %+v", letva, karika, ima, z)
		}
	}
}

// Dnevni model kojem ulaz nema mjerenja dva i pol dana: bez zamjene ne
// računa, a sa zamjenom računa i u izdanju stoji napomena.
func TestDnevnoSaZamjenomUlaza(t *testing.T) {
	zadnji := time.Date(2026, 10, 2, 5, 0, 0, 0, time.UTC)
	sada := zadnji.Unix() / 3600
	c := DnevniCilj{Letva: "cilj-z", Ulazi: []string{"ulaz-z"}}
	o := dnevneProbe(t, zadnji, []DnevniCilj{c}, map[string][]*DnevniModel{"cilj-z": {{Cilj: c}}},
		map[string]int{"cilj-z": 300, "susjed-z": 200})
	dodajSatnaOcitanja(t, o.Ocitanja, "ulaz-z", zadnji.Add(-120*time.Hour), zadnji.Add(-60*time.Hour), func(int) int { return 150 })
	dodajPravcuKrivulju(t, o.Arhiva, 1, "ulaz-z", "2000-01-01", "")
	dodajPravcuKrivulju(t, o.Arhiva, 2, "susjed-z", "2000-01-01", "")
	ctx := context.Background()

	postavi(t, &ZamjeneUlaza, map[string]ZamjenaUlaza{})
	_, _, bez, _, _, _, zam := o.dnevno(ctx, sada, zadnji.Add(-Unatrag))
	var nepotpuni *NepotpuniDani
	if !errors.As(bez["cilj-z"], &nepotpuni) || len(zam) != 0 {
		t.Fatalf("bez zamjene: %v, %+v", bez["cilj-z"], zam)
	}

	ZamjeneUlaza = map[string]ZamjenaUlaza{"ulaz-z": {Nacini: [][]DioZamjene{{{Letva: "susjed-z", Zastoj: -2}}}, Tocnost: 9}}
	dnevne, _, bez, izbor, _, _, zam := o.dnevno(ctx, sada, zadnji.Add(-Unatrag))
	if len(dnevne) == 0 || bez["cilj-z"] != nil {
		t.Fatalf("sa zamjenom: %d dnevnih, %v", len(dnevne), bez["cilj-z"])
	}
	if r := zam["ulaz-z"]; len(r) != 1 || r[0].Sljedece != 0 || r[0].Do != sada-2 {
		t.Errorf("rupe: %+v", zam)
	}
	if iz := izbor["rekonstrukcija:ulaz-z"]; !strings.Contains(iz.Opis, "iz kretanja vode letve susjed-z 2 h nizvodno") {
		t.Errorf("izbor: %+v", izbor)
	}
	ishod := &Ishod{}
	ishod.dodajRekonstruirano(zam)
	if len(ishod.Rekonstruirano["ulaz-z"]) != 1 {
		t.Errorf("ishod: %+v", ishod.Rekonstruirano)
	}
}
