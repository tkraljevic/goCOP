package izvori

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// SEBA datoteka bez temperature mora upisati vodostaj i preskočiti temperaturu
// uz napomenu u ispisu, ne dirajući zatečenu datoteku temperature.
func TestSEBABezTemperaturePreskaceTemperaturu(t *testing.T) {
	koren := t.TempDir()
	mapa := filepath.Join(koren, "dunav", "primjerovo")
	if err := os.MkdirAll(mapa, 0o755); err != nil {
		t.Fatal(err)
	}
	staraTemp := filepath.Join(mapa, "primjerovo_geolux-seba_temperatura_satni_2024.csv")
	if err := os.WriteFile(staraTemp, []byte("vrijeme_utc;temperatura_c\n2024-01-01 07:00:00;9.1\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	dat := []Datoteka{{Ime: "samo_h.csv", Sadrzaj: []byte(sebaGlava + "2025-01-01 12:00,5,1.234,\n")}}
	ishod, dnevnik, err := uvezi(t, "seba", dat, Zadatak{Koren: koren, Sliv: "dunav", Letva: "primjerovo"})
	if err != nil {
		t.Fatalf("SEBA bez temperature je pala: %v", err)
	}
	if len(ishod.Zapisano) != 1 || !strings.Contains(ishod.Zapisano[0], "primjerovo_geolux-seba_vodostaj_satni_2025.csv") {
		t.Errorf("zapisano: %v", ishod.Zapisano)
	}
	if !strings.Contains(dnevnik, "temperatura") || !strings.Contains(dnevnik, "preskočeno") {
		t.Errorf("dnevnik bez napomene o preskočenoj temperaturi:\n%s", dnevnik)
	}
	if _, err := os.Stat(staraTemp); err != nil {
		t.Errorf("zatečena temperatura je dirana: %v", err)
	}
}

// SEBA datoteka bez vodostaja (s temperaturom ili bez nje) mora se odbiti
// PRIJE nego što išta zamijeni; neuspjeli upis vraća grešku.
func TestSEBAPraznaOdbijaPrijeZamjene(t *testing.T) {
	koren := t.TempDir()
	mapa := filepath.Join(koren, "dunav", "primjerovo")
	if err := os.MkdirAll(mapa, 0o755); err != nil {
		t.Fatal(err)
	}
	stariH := filepath.Join(mapa, "primjerovo_geolux-seba_vodostaj_satni_2024.csv")
	staraT := filepath.Join(mapa, "primjerovo_geolux-seba_temperatura_satni_2024.csv")
	izvornoH := "vrijeme_utc;vodostaj_cm\n2024-01-01 07:00:00;111\n"
	izvornoT := "vrijeme_utc;temperatura_c\n2024-01-01 07:00:00;9.1\n"
	if err := os.WriteFile(stariH, []byte(izvornoH), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(staraT, []byte(izvornoT), 0o644); err != nil {
		t.Fatal(err)
	}

	for ime, redak := range map[string]string{
		"ni vodostaja ni temperature": "2025-01-01 12:00,5,,\n",
		"samo temperatura":            "2025-01-01 12:00,5,,8.5\n",
	} {
		dat := []Datoteka{{Ime: "prazno.csv", Sadrzaj: []byte(sebaGlava + redak)}}
		if _, _, err := uvezi(t, "seba", dat, Zadatak{Koren: koren, Sliv: "dunav", Letva: "primjerovo"}); err == nil {
			t.Fatalf("%s: SEBA je prošla", ime)
		}
		if b, err := os.ReadFile(stariH); err != nil || string(b) != izvornoH {
			t.Errorf("%s: stari vodostaj je promijenjen: %q (%v)", ime, string(b), err)
		}
		if b, err := os.ReadFile(staraT); err != nil || string(b) != izvornoT {
			t.Errorf("%s: stara temperatura je promijenjena: %q (%v)", ime, string(b), err)
		}
	}

	// Neuspjeli upis (zauzet sliv) vraća grešku.
	dat := []Datoteka{{Ime: "ok.csv", Sadrzaj: []byte(sebaGlava + "2025-01-01 12:00,5,1.234,8.5\n")}}
	if _, _, err := uvezi(t, "seba", dat, Zadatak{Koren: koren, Sliv: slivPodDatotekom(t, koren), Letva: "primjerovo"}); err == nil {
		t.Error("neuspio SEBA upis je prošao")
	}
}

// ARSO: ako je zatečeni niz protoka oštećen, uvoz mora pasti PRIJE nego što
// zamijeni zatečeni vodostaj. Prazna ARSO datoteka bez ijedne valjane
// vrijednosti odbija se prije upisa.
func TestARSONeMijenjaVodostajKadDrugaVelicinaPada(t *testing.T) {
	koren := t.TempDir()
	mapa := filepath.Join(koren, "drava", "primjerovo")
	if err := os.MkdirAll(mapa, 0o755); err != nil {
		t.Fatal(err)
	}
	stariH := filepath.Join(mapa, "primjerovo_arso_vodostaj_srednjak_2024.csv")
	izvornoH := "datum;vodostaj_cm\n2024-01-01;100\n"
	if err := os.WriteFile(stariH, []byte(izvornoH), 0o644); err != nil {
		t.Fatal(err)
	}
	// Zatečeni niz protoka ima treći stupac viška, pa Dopuni odbija upis.
	osteceniQ := filepath.Join(mapa, "primjerovo_arso_protok_srednjak_2024.csv")
	if err := os.WriteFile(osteceniQ, []byte("datum;protok_m3s\n2024-01-01;200;napomena\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	dat := []Datoteka{{Ime: "arso.csv", Sadrzaj: []byte(arsoGlava + "02.01.2024;150;250;8,2\n")}}
	if _, _, err := uvezi(t, "arso", dat, Zadatak{Koren: koren, Sliv: "drava", Letva: "primjerovo"}); err == nil {
		t.Fatal("ARSO s oštećenim zatečenim protokom je prošao")
	}
	b, err := os.ReadFile(stariH)
	if err != nil || string(b) != izvornoH {
		t.Errorf("vodostaj je zamijenjen iako je dopuna protoka pala:\n%s (%v)", string(b), err)
	}

	prazna := []Datoteka{{Ime: "prazno.csv", Sadrzaj: []byte(arsoGlava + "02.01.2024;;;\n")}}
	if _, _, err := uvezi(t, "arso", prazna, Zadatak{Koren: koren, Sliv: "drava", Letva: "primjerovo"}); err == nil {
		t.Fatal("prazna ARSO datoteka bez vrijednosti je prošla")
	}
}

// ARSO datoteka u kojoj su sve ćelije prazne odbija se već na pregledu, pa
// stranica nema što ponuditi za upis; ni upis je ne prikaže kao uspjeh.
func TestARSOPraznaOdbijaVecNaPregledu(t *testing.T) {
	koren := t.TempDir()
	prazna := []Datoteka{{Ime: "prazno.csv", Sadrzaj: []byte(arsoGlava + "02.01.2024;-;-;-\n")}}
	for _, probno := range []bool{true, false} {
		ishod, _, err := uvezi(t, "arso", prazna, Zadatak{Koren: koren, Sliv: "drava", Letva: "primjerovo", Probno: probno})
		if err == nil || !strings.Contains(err.Error(), "nema nijedne valjane vrijednosti") {
			t.Errorf("probno %v: greška %v", probno, err)
		}
		if len(ishod.Letve)+len(ishod.Zapisano) != 0 {
			t.Errorf("probno %v: ishod %+v", probno, ishod)
		}
	}
	if d := datoteke(t, koren); len(d) != 0 {
		t.Errorf("zapisano je %v", d)
	}
}

// Zamjena baca samo niz za koji datoteka ima vrijednosti: bez ijedne
// temperature zatečena temperatura ostaje, a pregled pokaže samo vodostaj.
func TestSEBABezTemperatureUzZamjenu(t *testing.T) {
	koren := t.TempDir()
	z := Zadatak{Koren: koren, Sliv: "dunav", Letva: "primjerovo"}
	oba := []Datoteka{{Ime: "oba.csv", Sadrzaj: []byte(sebaGlava + "2024-01-01 12:00,5,1.100,9.1\n")}}
	if _, _, err := uvezi(t, "seba", oba, z); err != nil {
		t.Fatal(err)
	}
	samoH := []Datoteka{{Ime: "samo_h.csv", Sadrzaj: []byte(sebaGlava + "2025-01-01 12:00,5,1.234,\n")}}
	z.Zamijeni = true
	for _, probno := range []bool{true, false} {
		z.Probno = probno
		ishod, _, err := uvezi(t, "seba", samoH, z)
		if err != nil {
			t.Fatalf("probno %v: %v", probno, err)
		}
		if len(ishod.Nizovi) != 1 || ishod.Nizovi[0].Velicina != "vodostaj" || ishod.Nizovi[0].Nestaje != 1 {
			t.Errorf("probno %v: nizovi %+v", probno, ishod.Nizovi)
		}
	}
	if d := strings.Join(datoteke(t, koren), " "); !strings.Contains(d, "temperatura_satni_2024.csv") ||
		!strings.Contains(d, "vodostaj_satni_2025.csv") || strings.Contains(d, "vodostaj_satni_2024.csv") {
		t.Errorf("u stablu je %s", d)
	}
}
