package main

import (
	"bytes"
	"strings"
	"testing"
	"time"

	"gocop/internal/models"
	"gocop/internal/repository"
)

// Letve i vrijednosti su izmišljene; pravi popis je izvan repozitorija.

func TestCitajPravilaKvara(t *testing.T) {
	ulaz := "\ufeffletva;od;do;najmanje;najvise;napomena\n" +
		"letva-probna;2026-03-01;2026-03-04;;;šum uređaja\n" +
		"\n" +
		"druga-probna;2026-03-05 15:00;2026-03-05 17:00;60;;kratki skok\n" +
		"treca-probna;2026-03-01;2026-03-20;;30;dno uređaja\n"
	p, err := citajPravilaKvara(strings.NewReader(ulaz))
	if err != nil {
		t.Fatal(err)
	}
	if len(p) != 3 {
		t.Fatalf("pravila: %+v", p)
	}
	if !p[0].Od.Equal(time.Date(2026, 3, 1, 0, 0, 0, 0, models.Zagreb)) || !p[0].Do.Equal(time.Date(2026, 3, 4, 23, 59, 59, 0, models.Zagreb)) {
		t.Errorf("do bez sata uključuje cijeli dan: %v – %v", p[0].Od, p[0].Do)
	}
	if p[0].Najmanje != nil || p[0].Najvise != nil || p[0].Napomena != "šum uređaja" {
		t.Errorf("prvo pravilo: %+v", p[0])
	}
	if !p[1].Do.Equal(time.Date(2026, 3, 5, 17, 0, 0, 0, models.Zagreb)) || p[1].Najmanje == nil || *p[1].Najmanje != 60 {
		t.Errorf("drugo pravilo: %+v", p[1])
	}
	if p[2].Najvise == nil || *p[2].Najvise != 30 {
		t.Errorf("treće pravilo: %+v", p[2])
	}
}

func TestCitajPravilaKvaraOdbijaPraznoKaoSve(t *testing.T) {
	glava := "letva;od;do;najmanje;najvise;napomena\n"
	for ime, ulaz := range map[string]string{
		"prazna datoteka": "",
		"bez zaglavlja":   "letva-probna;2026-03-01;2026-03-04;;;\n",
		"bez letve":       glava + ";2026-03-01;2026-03-04;;;\n",
		"bez početka":     glava + "letva-probna;;2026-03-04;;;\n",
		"bez kraja":       glava + "letva-probna;2026-03-01;;;;\n",
		"kriv datum":      glava + "letva-probna;1.3.2026.;2026-03-04;;;\n",
		"kriva granica":   glava + "letva-probna;2026-03-01;2026-03-04;puno;;\n",
	} {
		if p, err := citajPravilaKvara(strings.NewReader(ulaz)); err == nil {
			t.Errorf("%s: prihvaćeno %+v", ime, p)
		}
	}
}

func TestIspisKvarova(t *testing.T) {
	najmanje := 200
	pravilo := repository.PraviloKvara{Letva: "letva-probna", Od: time.Date(2026, 3, 3, 0, 0, 0, 0, models.Zagreb),
		Do: time.Date(2026, 3, 4, 23, 59, 59, 0, models.Zagreb), Najmanje: &najmanje}
	skupine := []repository.SkupinaKvara{
		{Letva: "letva-probna", Broj: 2, Od: time.Date(2026, 3, 2, 10, 0, 0, 0, models.Zagreb), Do: time.Date(2026, 3, 3, 13, 0, 0, 0, models.Zagreb),
			Najmanji: -1200, Najveci: -1102, Tragova: 2},
		{Letva: "letva-probna", Pravilo: &pravilo, Broj: 1, Od: time.Date(2026, 3, 3, 10, 0, 0, 0, models.Zagreb),
			Do: time.Date(2026, 3, 3, 10, 0, 0, 0, models.Zagreb), Najmanji: 250, Najveci: 250, Tragova: 1},
		{Letva: "druga-probna", Pravilo: &pravilo},
	}
	var b bytes.Buffer
	ispisiKvarove(&b, skupine, false)
	for _, want := range []string{
		"izvan općeg raspona", "2 očitanja, 2. 3. 2026. 10:00 – 3. 3. 2026. 13:00, od -1200 do -1102 cm",
		"3. 3. 2026. 00:00 – 4. 3. 2026. 23:59, od 200 cm", "1 očitanje, 3. 3. 2026. 10:00 – 3. 3. 2026. 10:00, od 250 do 250 cm",
		"nijedno očitanje", "Uklonilo bi se 3 očitanja. Ništa nije promijenjeno",
	} {
		if !strings.Contains(b.String(), want) {
			t.Errorf("ispis bez upisa nema %q:\n%s", want, b.String())
		}
	}
	b.Reset()
	ispisiKvarove(&b, skupine, true)
	if !strings.Contains(b.String(), "Uklonjeno je 3 očitanja, upisano 3 traga u odbačena očitanja.") {
		t.Errorf("ispis s upisom:\n%s", b.String())
	}
}

func TestPodrijetlaPreuzetihNemajuRucna(t *testing.T) {
	p := podrijetlaPreuzetih()
	if len(p) == 0 {
		t.Fatal("nema podrijetla")
	}
	for _, x := range p {
		if x == "" {
			t.Error("prazno podrijetlo bi uzelo i ručna očitanja")
		}
	}
}
