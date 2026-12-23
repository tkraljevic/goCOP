package repository

import (
	"context"
	"errors"
	"testing"
	"time"

	"gocop/internal/models"
)

// Letva Lipovac i sve brojke su izmišljene (bazaSJavnim).

// zaboraviLipovac doda arhivi najviši vodostaj 2. 3. u 3 h, jedan izvan
// općeg raspona i ispravak 1. 3. u 6 h na 118, i zapamti da je baza zaboravila javna očitanja od 1. 3.
// do kraja 3. 3. Očitanje 3. 3. u 6 h ostaje i u bazi (140), a arhiva ga
// drži ispravljenog (143).
func zaboraviLipovac(t *testing.T) (*ReadingRepository, *ArhivaRepository) {
	t.Helper()
	repo, arh := bazaSJavnim(t, `INSERT INTO ocitanja VALUES (1, `+itoa64(satJavni(2, 3).Unix())+`, 175.6),
		(1, `+itoa64(satJavni(1, 12).Unix())+`, 98765), (5, `+itoa64(satJavni(1, 6).Unix())+`, 118)`)
	if err := repo.ZapamtiZaboravljeno(context.Background(), ZaboravljenoRazdoblje{StationID: letvaJavna,
		Origin: podrijetloJ, Od: satJavni(1, 6), Do: satJavni(4, 0)}); err != nil {
		t.Fatal(err)
	}
	return repo, arh
}

func razineKandidata(k []KandidatKrajnosti) []int {
	out := make([]int, len(k))
	for i, x := range k {
		out[i] = x.LevelCm
	}
	return out
}

// Očitanje koje je samo u arhivi, starije od onoga što baza drži, ulazi u
// krajnosti: najviši je 176 iz arhive, najniži 118 iz arhive (ispravljen
// po ručnom očitanju, a izvor je rekao 120). Trenutak koji
// je i u bazi uzima se iz baze (140, ne 143), a vodostaj izvan raspona iz
// arhive broji se kao izvan raspona. Kvar i drugi izvor arhive ne ulaze.
func TestKrajnostiIzArhive(t *testing.T) {
	repo, _ := zaboraviLipovac(t)
	ctx := context.Background()
	k := repo.KandidatiKrajnosti(ctx, letvaJavna, 3)
	if got := razineKandidata(k.Najvisa); !jednako(got, []int{176, 140, 131}) {
		t.Errorf("najviša %v, želim 176, 140, 131", got)
	}
	if got := razineKandidata(k.Najniza); !jednako(got, []int{118, 130, 131}) {
		t.Errorf("najniža %v, želim 118, 130, 131", got)
	}
	if k.IzvanRaspona != 1 {
		t.Errorf("izvan raspona %d, želim 1", k.IzvanRaspona)
	}
	v := k.Najvisa[0]
	if v.Izvor != podrijetloJ || v.Odakle != "očitanja" || v.Rucno || !v.Kad.Equal(satJavni(2, 3)) || v.OnDate != "2026-03-02" {
		t.Errorf("najviši iz arhive: %+v", v)
	}
	kr := repo.Krajnosti(ctx, letvaJavna)
	if len(kr) != 2 || kr[0].Kind != models.ExtremeMax || kr[0].LevelCm != 176 || kr[1].LevelCm != 118 {
		t.Errorf("krajnosti %+v", kr)
	}
	if prvo, ima := repo.PrvoOcitanje(ctx, letvaJavna); !ima || !prvo.Equal(satJavni(1, 6)) {
		t.Errorf("prvo očitanje %v %v, želim 1. 3. u 6 h", prvo, ima)
	}
}

// Bez zaborava krajnosti i prvo očitanje su samo iz baze; kad je baza
// zaboravila, a arhiva nije otvorena, krajnosti nema (ne pokazuju se samo
// zadnji dani kao da su sve).
func TestKrajnostiBezArhive(t *testing.T) {
	repo, _ := bazaSJavnim(t)
	ctx := context.Background()
	k := repo.KandidatiKrajnosti(ctx, letvaJavna, 3)
	if got := razineKandidata(k.Najvisa); !jednako(got, []int{140, 131}) {
		t.Errorf("bez zaborava najviša %v", got)
	}
	if prvo, ima := repo.PrvoOcitanje(ctx, letvaJavna); !ima || !prvo.Equal(satJavni(2, 7)) {
		t.Errorf("bez zaborava prvo očitanje %v", prvo)
	}
	repo, _ = zaboraviLipovac(t)
	repo.PostaviJavnaIzArhive(func() *ArhivaRepository { return nil }, map[string]string{podrijetloJ: "hv-uzivo"})
	if k := repo.KandidatiKrajnosti(ctx, letvaJavna, 3); k.Najvisa != nil || k.Najniza != nil {
		t.Errorf("bez arhive %+v", k)
	}
	if _, err := repo.krajnostiIzArhive(ctx, letvaJavna, "lipovac", 0, 1000, 3); !errors.Is(err, ErrArhivaZaboravljenih) {
		t.Errorf("greška bez arhive: %v", err)
	}
}

// Arhiva koja se ne da pročitati ne daje krajnosti samo iz baze ni prvo
// očitanje iz arhive; arhiva koje nema daje prazno bez greške.
func TestKrajnostiKvarArhive(t *testing.T) {
	repo, arh := zaboraviLipovac(t)
	ctx := context.Background()
	if err := arh.db.Close(); err != nil {
		t.Fatal(err)
	}
	if k := repo.KandidatiKrajnosti(ctx, letvaJavna, 3); k.Najvisa != nil || k.Najniza != nil {
		t.Errorf("uz pokvarenu arhivu %+v", k)
	}
	if prvo, ima := repo.PrvoOcitanje(ctx, letvaJavna); !ima || !prvo.Equal(satJavni(2, 7)) {
		t.Errorf("uz pokvarenu arhivu prvo očitanje %v, želim prvo iz baze", prvo)
	}
	rz := []RazdobljeArhive{{Od: satJavni(1, 0), Do: satJavni(4, 0)}}
	if _, err := arh.KrajnostiJavnih(ctx, "lipovac", "hv-uzivo", rz, 0, 1000, 3); err == nil {
		t.Error("krajnosti iz pokvarene arhive bez greške")
	}
	var nema *ArhivaRepository
	if k, err := nema.KrajnostiJavnih(ctx, "lipovac", "hv-uzivo", rz, 0, 1000, 3); k.Najvisa != nil || err != nil {
		t.Errorf("bez arhive %+v %v", k, err)
	}
}

// Razdoblje počinje u 6:20 na obrisanom očitanju, a arhiva drži 6 h (118).
// Vodostaj 1. 3. u 23 h po našem je vremenu 2. 3. Trenutak u dva razdoblja
// broji se jednom (130 i jedan izvan raspona), a vodostaj na samom kraju
// razdoblja (190 u ponoć 4. 3.) baza nije zaboravila.
func TestKrajnostiRuboviRazdoblja(t *testing.T) {
	repo, _ := bazaSJavnim(t, `INSERT INTO ocitanja VALUES (1, `+itoa64(satJavni(1, 23).Unix())+`, 180.2),
		(1, `+itoa64(satJavni(4, 0).Unix())+`, 190), (1, `+itoa64(satJavni(2, 12).Unix())+`, 98765),
		(5, `+itoa64(satJavni(1, 6).Unix())+`, 118)`)
	ctx := context.Background()
	for _, z := range [][2]time.Time{{satJavni(1, 6).Add(20 * time.Minute), satJavni(4, 0)}, {satJavni(2, 0), satJavni(2, 20)}} {
		if err := repo.ZapamtiZaboravljeno(ctx, ZaboravljenoRazdoblje{StationID: letvaJavna,
			Origin: podrijetloJ, Od: z[0], Do: z[1]}); err != nil {
			t.Fatal(err)
		}
	}
	k := repo.KandidatiKrajnosti(ctx, letvaJavna, 3)
	if got := razineKandidata(k.Najvisa); !jednako(got, []int{180, 140, 131}) {
		t.Errorf("najviša %v, želim 180, 140, 131", got)
	}
	if got := razineKandidata(k.Najniza); !jednako(got, []int{118, 130, 131}) {
		t.Errorf("najniža %v, želim 118, 130, 131", got)
	}
	if k.IzvanRaspona != 1 {
		t.Errorf("izvan raspona %d, želim 1", k.IzvanRaspona)
	}
	if v := k.Najvisa[0]; v.OnDate != "2026-03-02" || !v.IzArhive || k.Najvisa[1].IzArhive {
		t.Errorf("najviši %+v, želim 2. 3. iz arhive, a drugi iz baze", v)
	}
}

// Izvor je zašutio, a baza je zaboravila sva njegova očitanja: prvo
// očitanje je prvi vodostaj u arhivi, ne početak razdoblja. Razdoblje bez
// ijednog vodostaja u arhivi ne pomiče prvo očitanje.
func TestPrvoOcitanjeSamoIzArhive(t *testing.T) {
	repo, _ := bazaSJavnim(t)
	ctx := context.Background()
	if err := repo.ZapamtiZaboravljeno(ctx, ZaboravljenoRazdoblje{StationID: letvaJavna,
		Origin: podrijetloJ, Od: satJavni(10, 0), Do: satJavni(11, 0)}); err != nil {
		t.Fatal(err)
	}
	if prvo, ima := repo.PrvoOcitanje(ctx, letvaJavna); !ima || !prvo.Equal(satJavni(2, 7)) {
		t.Errorf("uz prazno razdoblje prvo očitanje %v, želim 2. 3. u 7 h iz baze", prvo)
	}
	if err := repo.ZapamtiZaboravljeno(ctx, ZaboravljenoRazdoblje{StationID: letvaJavna,
		Origin: podrijetloJ, Od: satJavni(1, 2), Do: satJavni(4, 0)}); err != nil {
		t.Fatal(err)
	}
	if _, err := repo.db.Exec(`DELETE FROM readings`); err != nil {
		t.Fatal(err)
	}
	if prvo, ima := repo.PrvoOcitanje(ctx, letvaJavna); !ima || !prvo.Equal(satJavni(1, 6)) {
		t.Errorf("prvo očitanje %v %v, želim 1. 3. u 6 h iz arhive", prvo, ima)
	}
}

// Kad se razdoblja zaborava ne daju pročitati, krajnosti nema: ne
// pokazuju se samo zadnji dani kao da su sve.
func TestKrajnostiBezRazdoblja(t *testing.T) {
	repo, _ := zaboraviLipovac(t)
	if _, err := repo.db.Exec(`DROP TABLE zaboravljena_javna`); err != nil {
		t.Fatal(err)
	}
	if k := repo.KandidatiKrajnosti(context.Background(), letvaJavna, 3); k.Najvisa != nil || k.Najniza != nil {
		t.Errorf("bez razdoblja %+v", k)
	}
}

// Krajnosti iz arhive se pamte, a računaju iznova kad baza zaboravi novo
// razdoblje (i produži staro) ili stigne nova arhiva (paket). Arhiva drži i 205 4. 3. u 12 h,
// izvan zaboravljenog.
func TestKrajnostiIzArhivePamte(t *testing.T) {
	repo, arh := bazaSJavnim(t, `INSERT INTO ocitanja VALUES (1, `+itoa64(satJavni(2, 3).Unix())+`, 175.6),
		(1, `+itoa64(satJavni(4, 12).Unix())+`, 205)`)
	ctx := context.Background()
	trenutna := arh // čitač arhive koji program trenutno daje
	repo.PostaviJavnaIzArhive(func() *ArhivaRepository { return trenutna }, map[string]string{podrijetloJ: "hv-uzivo"})
	zaboravi := func(od, do time.Time) {
		if err := repo.ZapamtiZaboravljeno(ctx, ZaboravljenoRazdoblje{StationID: letvaJavna,
			Origin: podrijetloJ, Od: od, Do: do}); err != nil {
			t.Fatal(err)
		}
	}
	najvisi := func() int {
		k := repo.KandidatiKrajnosti(ctx, letvaJavna, 3)
		if len(k.Najvisa) == 0 {
			return 0
		}
		return k.Najvisa[0].LevelCm
	}
	zaboravi(satJavni(1, 6), satJavni(4, 0))
	if v := najvisi(); v != 176 {
		t.Fatalf("najviši %d, želim 176", v)
	}
	// podmetnuto u zapamćeno: dok se ništa ne promijeni, čita se odande
	z := repo.javna.krajnosti.letve[letvaJavna]
	z.k.najvisa = []KandidatKrajnosti{{KrajnostIzNiza: models.KrajnostIzNiza{LevelCm: 500}, Kad: satJavni(1, 1)}}
	repo.javna.krajnosti.letve[letvaJavna] = z
	if v := najvisi(); v != 500 {
		t.Errorf("najviši %d, želim zapamćeni 500", v)
	}
	trenutna = &ArhivaRepository{db: arh.db}
	if v := najvisi(); v != 176 {
		t.Errorf("uz novu arhivu najviši %d, želim 176", v)
	}
	zaboravi(satJavni(4, 0), satJavni(5, 0)) // produži zapisano razdoblje
	if v := najvisi(); v != 205 {
		t.Errorf("uz produženo razdoblje najviši %d, želim 205", v)
	}
}

// Krajnosti dviju skupina razdoblja spajaju se kao jedan upit: od krajnjeg
// prema sredini, uz jednake vrijednosti prvo raniji, a prvi trenutak je
// raniji od dvaju (nula znači da ga nema).
func TestSpojiKrajnostiSkupina(t *testing.T) {
	a := KrajnostiJavnih{Najvisa: []TrenutakVodostaja{{Kad: satJavni(2, 0), Cm: 150}}, Najniza: []TrenutakVodostaja{{Kad: satJavni(2, 0), Cm: 150}},
		IzvanRaspona: 1, Prvi: satJavni(2, 0)}
	b := KrajnostiJavnih{Najvisa: []TrenutakVodostaja{{Kad: satJavni(1, 0), Cm: 150}, {Kad: satJavni(1, 1), Cm: 200}},
		Najniza: []TrenutakVodostaja{{Kad: satJavni(1, 0), Cm: 150}, {Kad: satJavni(1, 1), Cm: 100}}, IzvanRaspona: 2}
	k := spojiJavne(a, b, 2)
	if len(k.Najvisa) != 2 || k.Najvisa[0].Cm != 200 || !k.Najvisa[1].Kad.Equal(satJavni(1, 0)) {
		t.Errorf("najviši %+v", k.Najvisa)
	}
	if len(k.Najniza) != 2 || k.Najniza[0].Cm != 100 || !k.Najniza[1].Kad.Equal(satJavni(1, 0)) {
		t.Errorf("najniži %+v", k.Najniza)
	}
	if k.IzvanRaspona != 3 || !k.Prvi.Equal(satJavni(2, 0)) {
		t.Errorf("izvan %d, prvi %v", k.IzvanRaspona, k.Prvi)
	}
	if p := spojiJavne(KrajnostiJavnih{}, a, 2).Prvi; !p.Equal(satJavni(2, 0)) {
		t.Errorf("prvi uz praznu skupinu %v", p)
	}
	if p := spojiJavne(a, KrajnostiJavnih{Prvi: satJavni(1, 0)}, 2).Prvi; !p.Equal(satJavni(1, 0)) {
		t.Errorf("raniji prvi %v", p)
	}
}
