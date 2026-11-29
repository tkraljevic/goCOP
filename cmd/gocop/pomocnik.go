package main

import (
	"context"
	"database/sql"
	"log"
	"path/filepath"

	"gocop/internal/pomocnik"
	webdatoteke "gocop/web"
)

// pomocnikCvora je sloj alata pomoćnika na ovom čvoru: servis i baza
// sjemenki (sjemenke.db uz gocop.db). Još ga ništa ne izlaže; MCP dolazi
// poslije (plan „Pomoćnik i MCP”, PR 2).
type pomocnikCvora struct {
	servis *pomocnik.Servis
	znanje *pomocnik.Znanje
}

// predlozakPomoci je Pomoć programa, iz koje se slažu odlomci za pretragu
var predlozakPomoci = "templates/pomoc.html"

// alatiPomocnika su alati na popisu pomoćnika (test podmeće neispravan popis)
var alatiPomocnika = pomocnik.OsnovniAlati

// pokreniPomocnika otvara sjemenke.db, upiše u nju sjemenke i Pomoć ovog
// izdanja i složi servis s osnovnim alatima. Kad sjemenke.db ne može
// otvoriti, to zapiše u dnevnik i vrati pomoćnika bez servisa: čvor radi
// dalje i bez njega.
func pokreniPomocnika(dbPath string, baza *sql.DB, moduli pomocnik.Vidljivost, ustroj pomocnik.Ustroj, izdanje string) *pomocnikCvora {
	put := filepath.Join(filepath.Dir(dbPath), "sjemenke.db")
	pomoc, err := webdatoteke.Files.ReadFile(predlozakPomoci)
	if err != nil {
		log.Printf("Pomoćnik nije pokrenut: Pomoć se ne čita: %v", err)
		return &pomocnikCvora{}
	}
	znanje, err := pomocnik.PripremiZnanje(context.Background(), put, string(pomoc), izdanje)
	if err != nil {
		log.Printf("Pomoćnik nije pokrenut: sjemenke %s: %v", put, err)
		return &pomocnikCvora{}
	}
	servis, err := pomocnik.Novi(pomocnik.Postavke{
		Alati:  alatiPomocnika(pomocnik.Izvori{Ustroj: ustroj, Moduli: moduli, Znanje: znanje}),
		Moduli: moduli, Zapis: pomocnik.NoviZapisPoziva(baza)})
	if err != nil {
		log.Printf("Pomoćnik nije pokrenut: %v", err)
		return &pomocnikCvora{znanje: znanje}
	}
	return &pomocnikCvora{servis: servis, znanje: znanje}
}

// Zatvori zatvara bazu sjemenki, kad je otvorena
func (p *pomocnikCvora) Zatvori() error {
	if p.znanje == nil {
		return nil
	}
	return p.znanje.Zatvori()
}
