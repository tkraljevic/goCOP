package pomocnik

// Tijek pitanja za zapisivač: program ga daje zapisivaču, a zapisivač ga
// anonimizira i sprema za učenje. Bez zapisivača razgovor ništa ne sprema.

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"regexp"
	"time"

	"gocop/internal/models"
)

// Prekidi pitanja bez odgovora
const (
	PrekidModel  = "greška modela"
	PrekidPrazno = "prazan odgovor"
	PrekidRok    = "rok"
	// PrekidBezAlata: model nije pročitao nijedan podatak, a korisnik je
	// dobio zamjenski odgovor
	PrekidBezAlata = "bez alata"
)

// Tijek je jedno pitanje kako ga je program vodio, s pravim imenima: ide
// samo do zapisivača, koji ga anonimizira prije spremanja
type Tijek struct {
	Korisnik Korisnik
	Razgovor string // oznaka razgovora bez rednog broja
	Redni    int    // redni broj pitanja u razgovoru, od 1
	Stranica string // putanja stranice s koje je pitano
	Poruke   []Poruka
	Alati    []OpisAlata
	Kontekst int // poruka ranijeg razgovora iza upute
	Prekid   string
	Vrijeme  time.Time
}

// Zapisivac prima svako dovršeno pitanje Letvici
type Zapisivac interface {
	ZapisiTijek(ctx context.Context, t Tijek)
}

// oznakaRazgovora: razgovor-GGGGMMDD-<nasumično>
var oznakaRazgovora = regexp.MustCompile(`^razgovor-\d{8}-[0-9a-f]{12}$`)

// OznakaRazgovora vraća oznaku iz preglednika kad je ispravna, inače novu.
// Nasumični dio, a ne brojač po danu, da bude jedinstvena među računalima.
func OznakaRazgovora(izPreglednika string, sad time.Time) string {
	if oznakaRazgovora.MatchString(izPreglednika) {
		return izPreglednika
	}
	b := make([]byte, 6)
	_, _ = rand.Read(b)
	return "razgovor-" + sad.In(models.Zagreb).Format("20060102") + "-" + hex.EncodeToString(b)
}

// oznaciPozive: poziv bez id-a dobije id kao u sakupljaču, da mu se
// rezultat može pridružiti; n je broj poruka prije odgovora
func oznaciPozive(pozivi []PozivAlat, n int) {
	for i := range pozivi {
		if pozivi[i].ID == "" {
			pozivi[i].ID = fmt.Sprintf("poziv-%d-%d", n, i+1)
		}
		if pozivi[i].Type == "" {
			pozivi[i].Type = "function"
		}
	}
}
