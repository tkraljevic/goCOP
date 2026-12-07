package service

import (
	"strings"
	"testing"

	"github.com/google/uuid"

	"gocop/internal/models"
)

// Vrsta koje još ima u skladištu, na terenu ili na putu ne smije se
// ugasiti: ugašena ne ulazi u stanje, pa bi roba nestala iz programa i ne
// bi se dala ni izdati ni otpisati. Kad je nigdje nema, gasi se bez zapreke.
func TestMtsVrstaSeNeGasiDokJeIma(t *testing.T) {
	s, sk, ctx, u, uprava := pripremiMts(t)
	lopata := "lopata"
	obrana := uuid.New().String()
	provedi := func(z Zahvat) {
		t.Helper()
		z.SkladisteID, z.VrstaID = sk.ID, lopata
		if _, err := s.Provedi(ctx, u, uprava, z); err != nil {
			t.Fatal(err)
		}
	}
	naTeren := func(vrsta string, k float64) Zahvat {
		return Zahvat{Vrsta: vrsta, Kolicina: k, AreaID: 34, SectionCode: "B.34.1", JournalID: obrana}
	}

	// 20 lopata: 5 na dionici, 3 još na putu prema njoj, 12 u skladištu
	provedi(Zahvat{Vrsta: models.PrometPrimka, Kolicina: 20})
	provedi(naTeren(models.PrometIzdano, 5))
	zaprimiSve(t, s, ctx, u)
	provedi(naTeren(models.PrometIzdano, 3))

	ugasi := func() error {
		t.Helper()
		v, err := s.Vrsta(ctx, lopata)
		if err != nil || v == nil {
			t.Fatalf("vrsta %s: %v", lopata, err)
		}
		v.Aktivna = false
		return s.SpremiVrstu(ctx, v)
	}
	err := ugasi()
	if err == nil {
		t.Fatal("ugašena je vrsta koje još ima u skladištu, na terenu i na putu")
	}
	for _, dio := range []string{"nije ugašena", "„Centralno skladište Osijek” 12 kom", "na terenu 5 kom", "na putu 3 kom", "otpiši"} {
		if !strings.Contains(err.Error(), dio) {
			t.Errorf("poruka %q ne kaže %q", err, dio)
		}
	}
	if v, err := s.Vrsta(ctx, lopata); err != nil || v == nil || !v.Aktivna {
		t.Errorf("vrsta je ipak ugašena: %+v", v)
	}
	if kolicinaU(t, s, ctx, sk.ID, lopata) != 12 {
		t.Errorf("lopate nestale iz skladišta: %v", kolicinaU(t, s, ctx, sk.ID, lopata))
	}

	// kad se sve otpiše i ugradi, vrsta se gasi i nestaje iz stanja
	provedi(Zahvat{Vrsta: models.PrometOtpis, Kolicina: 12})
	zaprimiSve(t, s, ctx, u)
	provedi(naTeren(models.PrometUtrosak, 8))
	if err := ugasi(); err != nil {
		t.Fatalf("prazna vrsta se ne gasi: %v", err)
	}
	stanje, err := s.StanjeSkladista(ctx, sk.ID, nil)
	if err != nil {
		t.Fatal(err)
	}
	for _, sv := range stanje {
		if sv.Vrsta.ID == lopata {
			t.Errorf("prazna ugašena vrsta je u stanju: %+v", sv)
		}
	}
}

// Vrsta ugašena prije ove provjere, kojoj je ostalo robe, i dalje se vidi u
// stanju skladišta i sektora, da roba ne nestane iz programa.
func TestMtsUgasenaVrstaSRobomOstajeUStanju(t *testing.T) {
	s, sk, ctx, u, uprava := pripremiMts(t)
	if _, err := s.Provedi(ctx, u, uprava, Zahvat{Vrsta: models.PrometPrimka, SkladisteID: sk.ID, VrstaID: "lopata", Kolicina: 7}); err != nil {
		t.Fatal(err)
	}
	v, err := s.Vrsta(ctx, "lopata")
	if err != nil || v == nil {
		t.Fatalf("vrsta lopata: %v", err)
	}
	v.Aktivna = false
	if err := s.repo.SaveVrsta(ctx, v); err != nil { // kao da je ugašena prije provjere
		t.Fatal(err)
	}
	if k := kolicinaU(t, s, ctx, sk.ID, "lopata"); k != 7 {
		t.Errorf("stanje skladišta ne pokazuje ugašenu vrstu s robom: %v", k)
	}
	sektor, err := s.StanjeSektora(ctx, "B", nil)
	if err != nil {
		t.Fatal(err)
	}
	nadjena := false
	for _, sv := range sektor {
		if sv.Vrsta.ID == "lopata" {
			nadjena = sv.Ukupno == 7
		}
	}
	if !nadjena {
		t.Error("stanje sektora ne pokazuje ugašenu vrstu s robom")
	}
	// izmjena već ugašene vrste nije gašenje, pa prolazi
	v.Napomena = "stari alat"
	if err := s.SpremiVrstu(ctx, v); err != nil {
		t.Errorf("izmjena ugašene vrste: %v", err)
	}
}
