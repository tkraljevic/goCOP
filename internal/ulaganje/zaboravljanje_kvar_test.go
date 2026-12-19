package ulaganje

import (
	"context"
	"database/sql"
	"testing"
	"time"

	"gocop/internal/arhiva"
)

// Popis kvarova programa prenosi kvar živog izvora i na pospremljene dojave
// iste letve (cop), pa ih gradnja odvoji u niz kvara (cop-kvar). Vrijednost
// je i dalje u arhivi, samo ne ulazi u spoj, pa je pospremanje mora naći
// ondje: inače stane pospremanje cijele letve. Nalaz pregleda #1117.
func TestZaboraviNalaziOdvojenoUNizuKvara(t *testing.T) {
	baza := operativa(t)
	upisiOcitanja(t, baza, idBatine,
		probno{id: "m1", sat: 1, cm: cm(-120)},
		probno{id: "m2", sat: 2, cm: cm(-121)},
		probno{id: "m3", sat: 3, cm: cm(-122)},
		probno{id: "m4", sat: 9, cm: cm(-130)},
	)
	koren := stablo(t)
	arh := izgradenaArhiva(t, koren)
	ctx := context.Background()
	z := Zahtjev{Baza: baza, Koren: koren, ArhivaPut: arh, Cvor: "cvor-probni", Letva: "batina",
		Od: pocetak, Do: pocetak.Add(24 * time.Hour), Izdanje: "2026-09-15"}
	p, err := Pripremi(ctx, z)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := p.Ulozi(ctx, z, nil); err != nil {
		t.Fatal(err)
	}

	// živi izvor u istim satima javlja iste krive vrijednosti, pod oznakom
	// kvara; prijenos ih odvaja i s dojava
	sat := func(h int) time.Time { return pocetak.Add(time.Duration(h) * time.Hour) }
	if _, err := arhiva.Upisi(koren, "dunav", "batina", "hv-uzivo", "vodostaj", "satni", []arhiva.Redak{
		{Vrijeme: sat(1), Vrijednost: -120}, {Vrijeme: sat(2), Vrijednost: -121}, {Vrijeme: sat(3), Vrijednost: -122},
	}); err != nil {
		t.Fatal(err)
	}
	kraj := sat(4)
	zivi := []arhiva.KvarPrograma{{Letva: "batina", Izvor: "hv-uzivo", Velicina: "vodostaj",
		Od: sat(0), Do: &kraj, Razlog: arhiva.RazlogOznaka}}
	preneseni, err := arhiva.PreneseniRetci(koren, "batina", zivi,
		arhiva.Prijenos{Ziv: func(izvor string) bool { return izvor == "hv-uzivo" }})
	if err != nil || len(preneseni) != 1 || preneseni[0].Izvor != IzvorDojave {
		t.Fatalf("preneseni retci %+v, %v", preneseni, err)
	}
	if err := arhiva.PisiKvarovePrograma(koren, append(zivi, preneseni...)); err != nil {
		t.Fatal(err)
	}
	if _, err := arhiva.Izgradi(koren, arh, "batina", nil); err != nil {
		t.Fatal(err)
	}
	if n := zapisaUNizu(t, arh, arhiva.Kvarni(IzvorDojave)); n != 3 {
		t.Fatalf("u nizu kvara dojava %d zapisa, želim 3", n)
	}

	ip, err := Zaboravi(ctx, baza, arh, idBatine, nil)
	if err != nil || ip.Obrisano != 4 {
		t.Fatalf("zaboravljanje uz odvojene dojave: %+v, %v", ip, err)
	}
}

// zapisaUNizu je broj zapisa Batinina niza izvora u arhivi.
func zapisaUNizu(t *testing.T, put, izvor string) int {
	t.Helper()
	a, err := sql.Open("sqlite", put)
	if err != nil {
		t.Fatal(err)
	}
	defer a.Close()
	var n int
	if err := a.QueryRow(`SELECT count(*) FROM ocitanja o JOIN nizovi n ON n.id = o.niz
		WHERE n.letva = 'batina' AND n.izvor = ? AND n.velicina = 'vodostaj'`, izvor).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}
