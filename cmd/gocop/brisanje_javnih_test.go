package main

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"gocop/internal/models"
	"gocop/internal/repository"
)

// Granica je ponoć po zagrebačkom vremenu 90 dana unatrag.
func TestGranicaJavnih(t *testing.T) {
	sad := time.Date(2026, 12, 3, 23, 30, 0, 0, time.UTC) // 4. 12. u Zagrebu
	want := time.Date(2026, 9, 5, 0, 0, 0, 0, models.Zagreb)
	if g := granicaJavnih(sad); !g.Equal(want) {
		t.Errorf("granica %v, očekivano %v", g, want)
	}
}

// Briše se jednom dnevno; greška se ponovi idući sat, a za vrijeme obrane
// toga dana se ne briše.
func TestBrisanjeJavnihJednomDnevno(t *testing.T) {
	ctx := context.Background()
	var pozivi int
	var greska error
	traje := false
	b := &brisanjeJavnih{
		zaboravi: func(_ context.Context, granica time.Time) (repository.IshodZaborava, error) {
			pozivi++
			return repository.IshodZaborava{Obrisano: 3, Verzija: 4, Kvar: 1}, greska
		},
		obrana: func(context.Context) (string, bool) { return "BP 16", traje },
	}
	dan := time.Date(2026, 12, 3, 9, 0, 0, 0, models.Zagreb)

	greska = errors.New("baza zauzeta")
	b.jednomDnevno(ctx, dan)
	if pozivi != 1 || b.dan != "" {
		t.Fatalf("greška: %d poziva, dan %q", pozivi, b.dan)
	}
	greska = nil
	b.jednomDnevno(ctx, dan.Add(time.Hour))
	b.jednomDnevno(ctx, dan.Add(2*time.Hour))
	if pozivi != 2 || b.dan != "2026-12-03" {
		t.Fatalf("isti dan: %d poziva, dan %q", pozivi, b.dan)
	}

	traje = true
	b.jednomDnevno(ctx, dan.AddDate(0, 0, 1))
	b.jednomDnevno(ctx, dan.AddDate(0, 0, 1).Add(time.Hour))
	if pozivi != 2 || b.dan != "2026-12-04" {
		t.Fatalf("obrana: %d poziva, dan %q", pozivi, b.dan)
	}
	traje = false
	b.jednomDnevno(ctx, dan.AddDate(0, 0, 2))
	if pozivi != 3 {
		t.Fatalf("dan nakon obrane: %d poziva", pozivi)
	}
}

// Brisanje je uključeno od izdanja 0.0.78. Kad se prekidač isključi,
// pozadinski posao se odmah vraća i ništa ne briše, ma koliko kratka bila
// odgoda.
func TestBrisanjeJavnihIskljuceno(t *testing.T) {
	if !brisanjeJavnihUkljuceno {
		t.Fatal("brisanje javnih očitanja je isključeno; od izdanja 0.0.78 je uključeno")
	}
	ukljuceno, odgoda, razmak := brisanjeJavnihUkljuceno, odgodaBrisanjaJavnih, razmakBrisanjaJavnih
	t.Cleanup(func() {
		brisanjeJavnihUkljuceno, odgodaBrisanjaJavnih, razmakBrisanjaJavnih = ukljuceno, odgoda, razmak
	})
	brisanjeJavnihUkljuceno = false
	odgodaBrisanjaJavnih, razmakBrisanjaJavnih = time.Millisecond, time.Millisecond
	b := &brisanjeJavnih{
		zaboravi: func(context.Context, time.Time) (repository.IshodZaborava, error) {
			t.Error("isključeno brisanje je brisalo")
			return repository.IshodZaborava{}, nil
		},
		obrana: func(context.Context) (string, bool) { return "", false },
	}
	gotovo := make(chan struct{})
	go func() { pokreniBrisanjeJavnih(context.Background(), b); close(gotovo) }()
	select {
	case <-gotovo:
	case <-time.After(5 * time.Second):
		t.Fatal("isključeni posao se nije vratio")
	}
}

// Pozadinski posao briše nakon odgode i staje s kontekstom. Sat je zadan: s
// pravim bi test pao noću, kad brisanje čeka da prođe termin sažimanja.
func TestPokreniBrisanjeJavnih(t *testing.T) {
	ukljuceno, odgoda, razmak := brisanjeJavnihUkljuceno, odgodaBrisanjaJavnih, razmakBrisanjaJavnih
	t.Cleanup(func() {
		brisanjeJavnihUkljuceno, odgodaBrisanjaJavnih, razmakBrisanjaJavnih = ukljuceno, odgoda, razmak
	})
	odgodaBrisanjaJavnih, razmakBrisanjaJavnih = time.Millisecond, time.Millisecond
	brisanjeJavnihUkljuceno = true

	ctx, stani := context.WithCancel(context.Background())
	podne := time.Date(2026, 12, 3, 12, 0, 0, 0, models.Zagreb)
	pozvano := make(chan time.Time, 1)
	b := &brisanjeJavnih{
		zaboravi: func(_ context.Context, granica time.Time) (repository.IshodZaborava, error) {
			select {
			case pozvano <- granica:
			default:
			}
			return repository.IshodZaborava{}, nil
		},
		obrana: func(context.Context) (string, bool) { return "", false },
		sat:    func() time.Time { return podne },
	}
	gotovo := make(chan struct{})
	go func() { pokreniBrisanjeJavnih(ctx, b); close(gotovo) }()
	select {
	case g := <-pozvano:
		if !g.Equal(granicaJavnih(podne)) {
			t.Errorf("granica %v nije po satu posla", g)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("brisanje nije pokrenuto")
	}
	stani()
	<-gotovo

	ctx2, stani2 := context.WithCancel(context.Background())
	stani2()
	odgodaBrisanjaJavnih = time.Hour
	pokreniBrisanjeJavnih(ctx2, b) // vraća se prije odgode
}

// Bez zadanog sata brisanje i prepoznavanje gledaju pravi: testovi petlji sat
// zadaju, pa ovo provjerava da u radu ne stoji.
func TestSatDnevnihPoslova(t *testing.T) {
	for ime, sat := range map[string]func() time.Time{
		"brisanje": (&brisanjeJavnih{}).sad, "prepoznavanje": (&prepoznavanjeDogadaja{}).sad,
	} {
		prije := time.Now()
		sad := sat()
		if poslije := time.Now(); sad.Before(prije) || sad.After(poslije) {
			t.Errorf("%s: sat %v, a mora biti između %v i %v", ime, sad, prije, poslije)
		}
	}
}

// Dnevnik nabraja obrisano po podrijetlu, abecedom.
func TestPoPodrijetlu(t *testing.T) {
	if got := poPodrijetlu(map[string]int{"vizugy": 40, "hv": 120}); got != "hv 120, vizugy 40" {
		t.Errorf("poPodrijetlu = %q", got)
	}
	if got := poPodrijetlu(nil); got != "" {
		t.Errorf("prazno = %q", got)
	}
}

// Kad neke letve nisu prošle, dnevnik ipak kaže koliko je obrisano, i da se
// brisanje ponavlja idući sat.
func TestBrisanjeJavnihDjelomicno(t *testing.T) {
	b := &brisanjeJavnih{
		zaboravi: func(context.Context, time.Time) (repository.IshodZaborava, error) {
			return repository.IshodZaborava{Obrisano: 3, Greske: 1}, errors.New("aljmas (hv-javno): arhiva zatvorena")
		},
		obrana: func(context.Context) (string, bool) { return "", false },
	}
	d := dnevnikTesta(t)
	b.jednomDnevno(context.Background(), time.Date(2026, 12, 3, 9, 0, 0, 0, models.Zagreb))
	s := d.String()
	if !strings.Contains(s, "obrisano 3") || !strings.Contains(s, "ponovit će se idući sat: aljmas") || b.dan != "" {
		t.Errorf("dnevnik %q, dan %q", s, b.dan)
	}
}
