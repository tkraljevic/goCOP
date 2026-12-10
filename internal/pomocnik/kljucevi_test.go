package pomocnik

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"
)

// Osobni ključ: prikaže se jednom, u bazi je samo sažetak, opozvan ili tuđi
// ključ ne prolazi, a zadnja upotreba se pamti.
func TestKljuceviPomocnika(t *testing.T) {
	o := novaOkolina(t)
	ctx := context.Background()
	k := NoviKljucevi(o.baza)
	k.SetSat(stalniSat())

	tajna, kp, err := k.Izradi(ctx, "osoba-a", "  LM Studio na laptopu ")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(tajna, predmetakKljuca) || kp.Ime != "LM Studio na laptopu" || kp.KorisnikID != "osoba-a" {
		t.Fatalf("ključ %q, %+v", tajna, kp)
	}
	var sazetak string
	if err := o.baza.QueryRow(`SELECT sazetak FROM pomocnik_kljucevi WHERE id = ?`, kp.ID).Scan(&sazetak); err != nil {
		t.Fatal(err)
	}
	if sazetak == tajna || strings.Contains(sazetak, tajna[len(predmetakKljuca):]) || sazetak != sazetakKljuca(tajna) {
		t.Errorf("u bazi mora biti samo sažetak: %q", sazetak)
	}

	nadjen, err := k.Provjeri(ctx, tajna)
	if err != nil || nadjen.ID != kp.ID || nadjen.KorisnikID != "osoba-a" {
		t.Fatalf("Provjeri: %+v, %v", nadjen, err)
	}
	for _, krivi := range []string{"", "gocop_", tajna + "x", strings.TrimPrefix(tajna, predmetakKljuca), noviKljuc()} {
		if _, err := k.Provjeri(ctx, krivi); !errors.Is(err, ErrNemaKljuca) {
			t.Errorf("Provjeri(%q) = %v", krivi, err)
		}
	}

	popis, err := k.Popis(ctx, "osoba-a")
	if err != nil || len(popis) != 1 || popis[0].ZadnjaUpotreba != nil {
		t.Fatalf("popis prije upotrebe: %+v, %v", popis, err)
	}
	if err := k.Upotrijebljen(ctx, kp.ID); err != nil {
		t.Fatal(err)
	}
	if popis, err = k.Popis(ctx, "osoba-a"); err != nil {
		t.Fatal(err)
	}
	if popis[0].ZadnjaUpotreba == nil || !popis[0].ZadnjaUpotreba.After(popis[0].Izraden) {
		t.Errorf("zadnja upotreba: %+v", popis[0])
	}
	if tudji, err := k.Popis(ctx, "osoba-b"); err != nil || len(tudji) != 0 {
		t.Errorf("tuđi popis: %+v", tudji)
	}

	// tuđi ključ se ne opoziva; svoj jednom
	if err := k.Opozovi(ctx, "osoba-b", kp.ID); !errors.Is(err, ErrNemaKljuca) {
		t.Errorf("tuđi opoziv: %v", err)
	}
	if err := k.Opozovi(ctx, "osoba-a", kp.ID); err != nil {
		t.Fatal(err)
	}
	if err := k.Opozovi(ctx, "osoba-a", kp.ID); !errors.Is(err, ErrNemaKljuca) {
		t.Errorf("drugi opoziv: %v", err)
	}
	if _, err := k.Provjeri(ctx, tajna); !errors.Is(err, ErrNemaKljuca) {
		t.Errorf("opozvan ključ prolazi: %v", err)
	}
	if popis, err := k.Popis(ctx, "osoba-a"); err != nil || len(popis) != 0 {
		t.Errorf("opozvan ključ u popisu: %+v", popis)
	}
}

// Ime ključa i najviše ključeva po osobi
func TestKljuceviGranice(t *testing.T) {
	o := novaOkolina(t)
	ctx := context.Background()
	k := NoviKljucevi(o.baza)
	for _, ime := range []string{"", "   ", strings.Repeat("ž", NajviseZnakovaImena+1), "red\nnovi"} {
		if _, _, err := k.Izradi(ctx, "osoba-a", ime); !errors.Is(err, ErrImeKljuca) {
			t.Errorf("ime %q: %v", ime, err)
		}
	}
	if ime, err := ImeKljuca(strings.Repeat("ž", NajviseZnakovaImena)); err != nil || ime == "" {
		t.Errorf("najdulje ime: %v", err)
	}
	for i := range NajviseKljuceva {
		if _, _, err := k.Izradi(ctx, "osoba-a", "ključ"); err != nil {
			t.Fatalf("ključ %d: %v", i, err)
		}
	}
	if _, _, err := k.Izradi(ctx, "osoba-a", "previše"); !errors.Is(err, ErrPrevisheKljuceva) {
		t.Errorf("previše ključeva: %v", err)
	}
	if _, _, err := k.Izradi(ctx, "osoba-b", "drugi"); err != nil {
		t.Errorf("granica je po osobi: %v", err)
	}
}

// Greške baze se vraćaju, ne gutaju
func TestKljuceviBezBaze(t *testing.T) {
	o := novaOkolina(t)
	ctx := context.Background()
	k := NoviKljucevi(o.baza)
	k.SetSat(func() time.Time { return time.Date(2026, 3, 10, 7, 30, 0, 0, time.UTC) })
	tajna, _, err := k.Izradi(ctx, "osoba-a", "probni")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := o.baza.Exec(`INSERT INTO pomocnik_kljucevi (id, korisnik_id, ime, sazetak, izraden) VALUES ('x', 'osoba-c', 'loš', 's', 'nije-vrijeme')`); err != nil {
		t.Fatal(err)
	}
	if _, err := k.Popis(ctx, "osoba-c"); err == nil {
		t.Error("loš redak u popisu")
	}
	// isti sažetak dvaput ne može (UNIQUE)
	if _, err := o.baza.Exec(`UPDATE pomocnik_kljucevi SET sazetak = ? WHERE id = 'x'`, sazetakKljuca(tajna)); err == nil {
		t.Error("isti sažetak dvaput")
	}
	if _, err := o.baza.Exec(`CREATE TRIGGER kvar_upisa BEFORE INSERT ON pomocnik_kljucevi WHEN NEW.ime = 'kvar'
		BEGIN SELECT RAISE(ABORT, 'izmišljen kvar'); END`); err != nil {
		t.Fatal(err)
	}
	if _, _, err := k.Izradi(ctx, "osoba-a", "kvar"); err == nil {
		t.Error("upis koji baza odbije")
	}
	if err := o.baza.Close(); err != nil {
		t.Fatal(err)
	}
	if _, _, err := k.Izradi(ctx, "osoba-a", "probni"); err == nil {
		t.Error("Izradi bez baze")
	}
	if _, err := k.Popis(ctx, "osoba-a"); err == nil {
		t.Error("Popis bez baze")
	}
	if err := k.Opozovi(ctx, "osoba-a", "x"); err == nil || errors.Is(err, ErrNemaKljuca) {
		t.Errorf("Opozovi bez baze: %v", err)
	}
	if _, err := k.Provjeri(ctx, tajna); err == nil || errors.Is(err, ErrNemaKljuca) {
		t.Errorf("Provjeri bez baze: %v", err)
	}
	if err := k.Upotrijebljen(ctx, "x"); err == nil {
		t.Error("Upotrijebljen bez baze")
	}
}

// Upis na ključu: zadano isključen, uključuje ga samo vlasnik ključa, a
// Provjeri ga vraća uz ključ
func TestUpisNaKljucu(t *testing.T) {
	o := novaOkolina(t)
	ctx := context.Background()
	k := NoviKljucevi(o.baza)
	tajna, kp, err := k.Izradi(ctx, "osoba-a", "Claude")
	if err != nil {
		t.Fatal(err)
	}
	if nadjen, err := k.Provjeri(ctx, tajna); err != nil || nadjen.Upis {
		t.Fatalf("novi ključ: %+v, %v", nadjen, err)
	}
	if err := k.PostaviUpis(ctx, "osoba-b", kp.ID, true); !errors.Is(err, ErrNemaKljuca) {
		t.Errorf("tuđi ključ: %v", err)
	}
	if err := k.PostaviUpis(ctx, "osoba-a", kp.ID, true); err != nil {
		t.Fatal(err)
	}
	if nadjen, err := k.Provjeri(ctx, tajna); err != nil || !nadjen.Upis {
		t.Errorf("uključen upis: %+v, %v", nadjen, err)
	}
	if err := k.Opozovi(ctx, "osoba-a", kp.ID); err != nil {
		t.Fatal(err)
	}
	if err := k.PostaviUpis(ctx, "osoba-a", kp.ID, false); !errors.Is(err, ErrNemaKljuca) {
		t.Errorf("opozvan ključ: %v", err)
	}
	o.baza.Close()
	if err := k.PostaviUpis(ctx, "osoba-a", kp.ID, false); err == nil || errors.Is(err, ErrNemaKljuca) {
		t.Errorf("zatvorena baza: %v", err)
	}
}
