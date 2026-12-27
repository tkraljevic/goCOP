package web

import (
	"context"
	"errors"
	"io"
	"os"
	"path/filepath"
	"testing"
	"time"

	"gocop/internal/arhiva"
	"gocop/internal/repository"
)

// Kad se kvar očisti iz arhive i arhiva ponovno izgradi, predmemorija
// godisnjiVodostaji mora se odbaciti isti dan (bez čekanja ponoći). Dok se
// datoteka arhive ne mijenja, čitanja nema; greška čitanja se ne pamti.
func TestGodisnjiVodostajiOdbacujuZapamcenoKadSeArhivaPromijeni(t *testing.T) {
	koren := t.TempDir()
	baza := filepath.Join(t.TempDir(), "arhiva.db")
	letva := "letva-proba"
	t1 := time.Date(2024, 6, 10, 0, 0, 0, 0, time.UTC)
	t2 := time.Date(2024, 6, 11, 0, 0, 0, 0, time.UTC)
	t3 := time.Date(2024, 6, 12, 0, 0, 0, 0, time.UTC)

	if _, err := arhiva.Upisi(koren, "sliv", letva, "hv-uzivo", "vodostaj", "dnevni", []arhiva.Redak{
		{Vrijeme: t1, Vrijednost: 200},
		{Vrijeme: t2, Vrijednost: 250},
		{Vrijeme: t3, Vrijednost: 420},
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := arhiva.Izgradi(koren, baza, "", io.Discard); err != nil {
		t.Fatal(err)
	}

	arh, err := repository.OpenArhiva(baza)
	if err != nil || arh == nil {
		t.Fatalf("OpenArhiva: %v %v", arh, err)
	}
	defer func() {
		if arh != nil {
			arh.Close()
		}
	}()
	h := &PrognozeHandler{arhiva: func() *repository.ArhivaRepository { return arh }}
	ctx := context.Background()

	// Prvo čitanje vidi kvar (420 cm)
	got := h.godisnje(ctx, []string{letva})
	if len(got[letva]) != 1 || got[letva][0].Max != 420 {
		t.Fatalf("prije čišćenja očekivan max 420, dobiveno: %+v", got)
	}

	// Dok se datoteka arhive ne mijenja, ponovni pozivi ne čitaju bazu
	arh.Close()
	for range 5 {
		got2 := h.godisnje(ctx, []string{letva})
		if len(got2[letva]) != 1 || got2[letva][0].Max != 420 {
			t.Fatalf("nepromijenjena arhiva ne smije ponovno čitati bazu: %+v", got2)
		}
		out, cekaju := h.krajnosti([]string{letva})
		if cekaju[letva] || out[letva][1] == nil || out[letva][1].Cm != 420 {
			t.Fatalf("krajnosti na nepromijenjenoj arhivi: out=%+v cekaju=%v", out, cekaju)
		}
	}

	// Ponovno otvori arhivu i očisti kvar (420 cm) preko popisa kvarova
	arh, err = repository.OpenArhiva(baza)
	if err != nil {
		t.Fatal(err)
	}
	kvaroviCSV := "letva;izvor;velicina;od;do;najmanje;najvise;napomena\n" +
		letva + ";hv-uzivo;vodostaj;;;400;;kvar mjerila\n"
	if err := os.WriteFile(filepath.Join(koren, "kvarovi.csv"), []byte(kvaroviCSV), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := arhiva.Izgradi(koren, baza, letva, io.Discard); err != nil {
		t.Fatal(err)
	}

	// Bez čekanja ponoći odmah mora vratiti novi maksimum (250 cm)
	got = h.godisnje(ctx, []string{letva})
	if len(got[letva]) != 1 || got[letva][0].Max != 250 {
		t.Fatalf("nakon čišćenja kvara očekivan max 250, dobiveno: %+v", got)
	}

	// Još jedna promjena arhive (čisti 250 -> ostaje 200): krajnosti ne smiju
	// vratiti zastarjeli 250 ni iz jučerašnje predmemorije
	kvaroviCSV2 := "letva;izvor;velicina;od;do;najmanje;najvise;napomena\n" +
		letva + ";hv-uzivo;vodostaj;;;240;;kvar mjerila\n"
	if err := os.WriteFile(filepath.Join(koren, "kvarovi.csv"), []byte(kvaroviCSV2), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := arhiva.Izgradi(koren, baza, letva, io.Discard); err != nil {
		t.Fatal(err)
	}
	h.godisnji.puni = true
	out, cekaju := h.krajnosti([]string{letva})
	if !cekaju[letva] || out[letva][1] != nil {
		t.Fatalf("nakon izmjene arhive krajnosti ne smiju vratiti stari max: out=%+v cekaju=%v", out, cekaju)
	}
	h.godisnji.puni = false

	// Greška čitanja na novoj datoteci arhive ne smije se zapamtiti
	arh.Close()
	buduce := time.Now().Add(2 * time.Second)
	if err := os.Chtimes(baza, buduce, buduce); err != nil {
		t.Fatal(err)
	}
	if gotErr := h.godisnje(ctx, []string{letva}); len(gotErr) != 0 {
		t.Fatalf("očekivan prazan odgovor uz zatvorenu arhivu: %+v", gotErr)
	}
	arh, err = repository.OpenArhiva(baza)
	if err != nil {
		t.Fatal(err)
	}
	got = h.godisnje(ctx, []string{letva})
	if len(got[letva]) != 1 || got[letva][0].Max != 200 {
		t.Fatalf("nakon greške čitanja idući poziv mora pročitati max 200, dobiveno: %+v", got)
	}

	// Pozadinsko punjenje iz krajnosti nakon promjene otiska
	buduce2 := buduce.Add(2 * time.Second)
	if err := os.Chtimes(baza, buduce2, buduce2); err != nil {
		t.Fatal(err)
	}
	_, cekaju = h.krajnosti([]string{letva})
	if !cekaju[letva] {
		t.Fatal("nakon nove promjene otiska letva mora čekati ponovno čitanje")
	}
	rok := time.Now().Add(2 * time.Second)
	for time.Now().Before(rok) {
		if out, c := h.krajnosti([]string{letva}); !c[letva] && out[letva][1] != nil && out[letva][1].Cm == 200 {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatal("pozadinsko punjenje nije obnovilo krajnost na 200 cm")
}

// Dok se otisak arhive ne mijenja, čita se točno jednom; kad se otisak
// promijeni, čita se ponovno; greška se ne pamti, a zastarjeli upis za stari
// otisak ne pregazi noviju predmemoriju.
func TestGodisnjiVodostajiBrojCitanjaIOtisak(t *testing.T) {
	var g godisnjiVodostaji
	o1 := repository.OtisakDatoteke{100, 1, 0, 0}
	o2 := repository.OtisakDatoteke{200, 2, 0, 0}
	citanja := 0
	citaj := func(v float64) func() ([]repository.GodinaVodostaja, error) {
		return func() ([]repository.GodinaVodostaja, error) {
			citanja++
			return []repository.GodinaVodostaja{{Godina: 2024, Max: v}}, nil
		}
	}

	for range 5 {
		g.osvjeziOtisak(o1)
		got, err := g.dohvati("letva-proba", o1, citaj(420))
		if err != nil || len(got) != 1 || got[0].Max != 420 {
			t.Fatalf("o1: %+v %v", got, err)
		}
	}
	if citanja != 1 {
		t.Fatalf("nepromijenjen otisak čitan %d puta, očekivano 1", citanja)
	}

	// Greška na novom otisku ne smije se zapamtiti
	g.osvjeziOtisak(o2)
	if _, err := g.dohvati("letva-proba", o2, func() ([]repository.GodinaVodostaja, error) {
		citanja++
		return nil, errors.New("arhiva zauzeta")
	}); err == nil {
		t.Fatal("očekivana greška čitanja")
	}
	got, err := g.dohvati("letva-proba", o2, citaj(250))
	if err != nil || len(got) != 1 || got[0].Max != 250 || citanja != 3 {
		t.Fatalf("nakon greške na o2: %+v %v citanja=%d", got, err, citanja)
	}

	// Zastarjeli upis za o1 ne smije pregaziti zapamćeno za o2
	g.zapamtiUz("letva-proba", []repository.GodinaVodostaja{{Godina: 2024, Max: 999}}, o1)
	if v, ima := g.izPredmemorije("letva-proba"); !ima || len(v) != 1 || v[0].Max != 250 {
		t.Fatalf("zastarjeli upis za stari otisak pregazio je predmemoriju: %+v", v)
	}

	// Čitanje započeto prije promjene ne pamti se, a zapamćeno za o2 ostaje
	if got, err := g.dohvati("letva-druga", o1, citaj(300)); err != nil || got[0].Max != 300 {
		t.Fatalf("čitanje uz stari otisak: %+v %v", got, err)
	}
	if _, ima := g.izPredmemorije("letva-druga"); ima {
		t.Error("zastarjelo čitanje je zapamćeno")
	}
	if _, ima := g.izPredmemorije("letva-proba"); !ima {
		t.Error("zastarjelo čitanje odbacilo je zapamćeno za novu arhivu")
	}

	// uskladiArhivuGodisnjih bez arhive vraća false
	if (&PrognozeHandler{arhiva: func() *repository.ArhivaRepository { return nil }}).uskladiArhivuGodisnjih() {
		t.Error("uskladiArhivuGodisnjih s nil arhivom mora vratiti false")
	}
}
