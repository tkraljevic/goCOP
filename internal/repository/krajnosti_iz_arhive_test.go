package repository

import (
	"context"
	"errors"
	"testing"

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
	out := KandidatiKrajnosti{Letva: "lipovac"}
	if err := repo.krajnostiIzArhive(ctx, letvaJavna, &out, 0, 1000, 3); !errors.Is(err, ErrArhivaZaboravljenih) {
		t.Errorf("greška bez arhive: %v", err)
	}
}

// Arhiva koja se ne da pročitati ne daje krajnosti samo iz baze; arhiva
// koje nema i traženih nula daju prazno bez greške.
func TestKrajnostiKvarArhive(t *testing.T) {
	repo, arh := zaboraviLipovac(t)
	ctx := context.Background()
	if err := arh.db.Close(); err != nil {
		t.Fatal(err)
	}
	if k := repo.KandidatiKrajnosti(ctx, letvaJavna, 3); k.Najvisa != nil || k.Najniza != nil {
		t.Errorf("uz pokvarenu arhivu %+v", k)
	}
	od, do := satJavni(1, 0), satJavni(4, 0)
	if _, err := arh.KrajnjiJavni(ctx, "lipovac", "hv-uzivo", od, do, 0, 1000, 3, true); err == nil {
		t.Error("najviši iz pokvarene arhive bez greške")
	}
	if _, err := arh.JavnihIzvanRaspona(ctx, "lipovac", "hv-uzivo", od, do, 0, 1000); err == nil {
		t.Error("izvan raspona iz pokvarene arhive bez greške")
	}
	var nema *ArhivaRepository
	if v, err := nema.KrajnjiJavni(ctx, "lipovac", "hv-uzivo", od, do, 0, 1000, 3, true); v != nil || err != nil {
		t.Errorf("bez arhive %v %v", v, err)
	}
	if n, err := nema.JavnihIzvanRaspona(ctx, "lipovac", "hv-uzivo", od, do, 0, 1000); n != 0 || err != nil {
		t.Errorf("bez arhive izvan raspona %d %v", n, err)
	}
}
