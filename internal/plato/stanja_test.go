package plato

import (
	"context"
	"errors"
	"testing"
	"time"

	"gocop/internal/models"
)

// Stanja vraća iste kvarove kao pojedinačno Stanje za nenaučene letve (s
// otvorenom ručnom oznakom i bez nje), naučene letve (kvar sa susjedom,
// ispravna, izuzeta), predmemoriju, dugi kvar koji traži starije očitanja
// susjeda (sPocetkom) te ispravno javlja greške baze i otkazivanje konteksta.
func TestProcjeniteljStanjaSkupno(t *testing.T) {
	ctx := context.Background()
	baza := probnaBaza(t)
	arhiva := probnaArhiva(t, map[string][]Tocka{
		"donji-brod":  godisnjiSvakih(2020, 400, 30, 8, 100),
		"gornji-brod": godisnji(2020, 320, 1, 0),
	})
	upisi(t, baza, "d", models.ReadingSourceImport, 0, spoji([]float64{404, 406, 408, 410}, isto(412, 20))...)
	upisi(t, baza, "g", models.ReadingSourceImport, 0, od(300, 2, 24)...)
	upisi(t, baza, "u", models.ReadingSourceImport, 0, isto(50, 20)...)

	sad := sat(23).Add(10 * time.Minute)
	p := Novi(baza, arhiva, nil, nil)
	p.sada = func() time.Time { return sad }

	// Prazan skup i samo prazne šifre
	if got, err := p.Stanja(ctx, nil); err != nil || len(got) != 0 {
		t.Fatalf("prazan skup: %+v %v", got, err)
	}
	if got, err := p.Stanja(ctx, []string{"", ""}); err != nil || len(got) != 0 {
		t.Fatalf("prazne šifre: %+v %v", got, err)
	}

	// Ručna oznaka na nenaučenoj izuzetoj letvi + nenaučena bez oznake
	if _, err := baza.Exec(`INSERT INTO kvarovi_uredjaja (id, letva, od, do_, razlog, oznacio, created_at, updated_at)
		VALUES ('oz-1', 'ustava-brod', ?, NULL, 'stoji', 'Ana Anić', ?, ?)`, sat(18).UTC(), sat(18).UTC(), sat(18).UTC()); err != nil {
		t.Fatal(err)
	}
	nenaucene, err := p.Stanja(ctx, []string{"ustava-brod", "gornji-brod", "ustava-brod"})
	if err != nil {
		t.Fatalf("nenaučene: %v", err)
	}
	if nenaucene["ustava-brod"] == nil || nenaucene["ustava-brod"].Oznaka == nil {
		t.Errorf("nenaučena s otvorenom oznakom mora vratiti oznaku: %+v", nenaucene["ustava-brod"])
	}
	if nenaucene["gornji-brod"] != nil {
		t.Errorf("nenaučena bez oznake mora biti nil: %+v", nenaucene["gornji-brod"])
	}

	// Nauči svojstva i usporedi Stanja s pojedinačnim Stanje
	ref := Novi(baza, arhiva, nil, nil)
	ref.sada = p.sada
	sifre := []string{"donji-brod", "gornji-brod", "ustava-brod"}
	for _, s := range sifre {
		if _, err := p.Svojstva(ctx, s); err != nil {
			t.Fatal(err)
		}
		if _, err := ref.Svojstva(ctx, s); err != nil {
			t.Fatal(err)
		}
	}
	got, err := p.Stanja(ctx, sifre)
	if err != nil {
		t.Fatalf("naučene hladno: %v", err)
	}
	for _, s := range sifre {
		want, err := ref.Stanje(ctx, s)
		if err != nil {
			t.Fatalf("ref %s: %v", s, err)
		}
		if (got[s] == nil) != (want == nil) {
			t.Fatalf("%s: got %+v, want %+v", s, got[s], want)
		}
		if got[s] != nil && (got[s].Vrsta != want.Vrsta || !got[s].Od.Equal(want.Od) || (got[s].Oznaka != nil) != (want.Oznaka != nil)) {
			t.Errorf("%s: razlika got %+v, want %+v", s, got[s], want)
		}
	}
	if got["donji-brod"] == nil || got["donji-brod"].Susjed == nil {
		t.Errorf("donji-brod mora imati potvrđen kvar sa susjedom: %+v", got["donji-brod"])
	}

	// Drugi poziv čita iz predmemorije (p.stanja)
	gotToplo, err := p.Stanja(ctx, sifre)
	if err != nil || gotToplo["donji-brod"] == nil || gotToplo["ustava-brod"] == nil {
		t.Fatalf("toplo: %+v %v", gotToplo, err)
	}

	// Dugi kvar dulji od ProzorStanja: sPocetkom povuče starije sate, pa
	// nizoviSusjedaIzSkupa za susjeda izvan prozora skupa zove p.Ocitanja.
	bazaDuga := probnaBaza(t)
	satiDugog := int(ProzorStanja/time.Hour) + 48
	upisi(t, bazaDuga, "d", models.ReadingSourceImport, 0, spoji([]float64{404, 406, 408, 410}, isto(412, satiDugog))...)
	gNiz := make([]float64, satiDugog+4)
	for i := range gNiz {
		k := i % 40
		if k > 20 {
			k = 40 - k
		}
		gNiz[i] = 300 + float64(k)*2
	}
	upisi(t, bazaDuga, "g", models.ReadingSourceImport, 0, gNiz...)
	pDugi := Novi(bazaDuga, arhiva, nil, nil)
	pDugi.sada = func() time.Time { return sat(satiDugog + 3).Add(10 * time.Minute) }
	if _, err := pDugi.Svojstva(ctx, "donji-brod"); err != nil {
		t.Fatal(err)
	}
	dugiGot, err := pDugi.Stanja(ctx, []string{"donji-brod"})
	if err != nil || dugiGot["donji-brod"] == nil {
		t.Fatalf("dugi kvar: %+v %v", dugiGot, err)
	}
}

// Greške čitanja i otkazani kontekst u Stanja: zatvorena baza, greška arhive
// (stara očitanja) i otkazivanje prije obrade označenih i naučenih letava.
func TestProcjeniteljStanjaGreskeIOtkaz(t *testing.T) {
	ctx := context.Background()
	baza := probnaBaza(t)
	upisi(t, baza, "d", models.ReadingSourceImport, 0, od(300, 2, 24)...)
	if _, err := baza.Exec(`INSERT INTO kvarovi_uredjaja (id, letva, od, do_, razlog, oznacio, created_at, updated_at)
		VALUES ('oz-1', 'ustava-brod', ?, NULL, 'stoji', 'Ana Anić', ?, ?)`, sat(18).UTC(), sat(18).UTC(), sat(18).UTC()); err != nil {
		t.Fatal(err)
	}
	sad := sat(23).Add(10 * time.Minute)

	// Greška dopune starim očitanjima (p.stara)
	pStara := Novi(baza, nil, nil, nil)
	pStara.sada = func() time.Time { return sad }
	pStara.PostaviStaraOcitanja(func(context.Context, string, time.Time, time.Time) ([]models.Reading, error) {
		return nil, errors.New("arhiva nedostupna")
	})
	if _, err := pStara.Svojstva(ctx, "donji-brod"); err != nil {
		t.Fatal(err)
	}
	if _, err := pStara.Stanja(ctx, []string{"ustava-brod"}); err == nil {
		t.Error("očekivana greška p.stara za označenu letvu")
	}
	if _, err := pStara.Stanja(ctx, []string{"donji-brod"}); err == nil {
		t.Error("očekivana greška p.stara za naučenu letvu")
	}

	// Otkazivanje konteksta u popuniOznacene i popuniIzracunate
	pOtkaz := Novi(baza, nil, nil, nil)
	pOtkaz.sada = func() time.Time { return sad }
	otkazan, odustani := context.WithCancel(ctx)
	odustani()
	if err := pOtkaz.popuniOznacene(otkazan, map[string]*Kvar{}, []string{"ustava-brod"}, map[string][]Oznaka{}, map[string][]Tocka{}, sad); !errors.Is(err, context.Canceled) {
		t.Errorf("popuniOznacene uz otkazan ctx: %v", err)
	}
	if err := pOtkaz.popuniIzracunate(otkazan, map[string]*Kvar{}, []string{"donji-brod"}, map[string][]Oznaka{}, map[string]Svojstva{}, map[string][]Tocka{}, sad.Add(-ProzorStanja), sad); !errors.Is(err, context.Canceled) {
		t.Errorf("popuniIzracunate uz otkazan ctx: %v", err)
	}

	// Greška baze u oznakeZaSifre i citajOcitanjaSkupa (zatvorena baza)
	zatvorena := probnaBaza(t)
	pZatv := Novi(zatvorena, nil, nil, nil)
	pZatv.sada = func() time.Time { return sad }
	if _, err := pZatv.Svojstva(ctx, "donji-brod"); err != nil {
		t.Fatal(err)
	}
	zatvorena.Close()
	if _, err := pZatv.Stanja(ctx, []string{"donji-brod"}); !errors.Is(err, ErrOznake) {
		t.Errorf("zatvorena baza oznakeZaSifre: %v", err)
	}
	if _, _, err := pZatv.ocitanjaZaStanja(ctx, nil, []string{"donji-brod"}, map[string]Svojstva{"donji-brod": {}}, sad); err == nil {
		t.Error("zatvorena baza ocitanjaZaStanja morala je javiti grešku")
	}
	// Zatvorena baza i kad registar nije u predmemoriji (sifreZaOcitanja greška)
	pBezReg := Novi(zatvorena, nil, nil, nil)
	if _, _, err := pBezReg.ocitanjaZaStanja(ctx, nil, []string{"donji-brod"}, map[string]Svojstva{}, sad); err == nil {
		t.Error("zatvorena baza ocitanjaZaStanja bez registra morala je javiti grešku")
	}

	// Greška čitanja očitanja nakon uspješnih oznaka (bez tablice readings)
	bezOcitanja := probnaBaza(t)
	pBezOc := Novi(bezOcitanja, nil, nil, nil)
	pBezOc.sada = func() time.Time { return sad }
	if _, err := pBezOc.Svojstva(ctx, "donji-brod"); err != nil {
		t.Fatal(err)
	}
	if _, err := bezOcitanja.Exec(`DROP TABLE readings`); err != nil {
		t.Fatal(err)
	}
	if _, err := pBezOc.Stanja(ctx, []string{"donji-brod"}); err == nil {
		t.Error("nedostajuća tablica readings mora vratiti grešku u Stanja")
	}

	// Greška u nizoviSusjedaIzSkupa (stara očitanja padaju za susjeda gornji-brod)
	pSusjedErr := Novi(baza, nil, nil, nil)
	pSusjedErr.sada = func() time.Time { return sad }
	if _, err := pSusjedErr.Svojstva(ctx, "donji-brod"); err != nil {
		t.Fatal(err)
	}
	pSusjedErr.PostaviStaraOcitanja(func(_ context.Context, stanicaID string, _, _ time.Time) ([]models.Reading, error) {
		if stanicaID == "g" {
			return nil, errors.New("greška susjeda")
		}
		return nil, nil
	})
	if _, err := pSusjedErr.Stanja(ctx, []string{"donji-brod"}); err == nil {
		t.Error("greška čitanja susjeda mora vratiti grešku u Stanja")
	}

	// Greška u sPocetkom unutar automatskiIzSkupa (zaglavljen početak na zatvorenoj bazi)
	zaglavljene := make([]Tocka, 20)
	for i := range zaglavljene {
		zaglavljene[i] = Tocka{Kad: sat(i), Cm: 412}
	}
	if _, err := pZatv.automatskiIzSkupa(ctx, "donji-brod", zaglavljene, Svojstva{Trajanje: ZadanoTrajanje}, map[string][]Tocka{}, sat(0), sat(20)); err == nil {
		t.Error("sPocetkom na zatvorenoj bazi mora vratiti grešku")
	}
}
