package main

import (
	"context"
	"database/sql"
	"log"
	"path/filepath"
	"slices"
	"time"

	"gocop/internal/models"
	"gocop/internal/pomocnik"
	"gocop/internal/web"
	webdatoteke "gocop/web"
)

// pomocnikCvora je sloj alata pomoćnika na ovom čvoru: servis, baza
// sjemenki (sjemenke.db uz gocop.db), MCP poslužitelj nad njima i osobni
// ključevi (u gocop.db), kojima program s modelom ulazi na /mcp
type pomocnikCvora struct {
	servis   *pomocnik.Servis
	znanje   *pomocnik.Znanje
	mcp      *pomocnik.MCP
	kljucevi *pomocnik.Kljucevi
}

// predlozakPomoci je Pomoć programa, iz koje se slažu odlomci za pretragu
var predlozakPomoci = "templates/pomoc.html"

// izvoriPomocnika su servisi čvora koje alati pomoćnika čitaju, isti kao
// na webu; kvarovi smiju biti prazni (bez provjere kvara mjerila).
// Prognoze čitaju bazu prognoza, kišu i snijeg poslužitelja tek pri
// pozivu, pa ih čvor smije dati prije nego što ih otvori; isto povijest
// (arhiva) i uzdužni profil.
type izvoriPomocnika struct {
	moduli    pomocnik.Vidljivost
	ustroj    pomocnik.Ustroj
	letve     pomocnik.Letve
	ocitanja  pomocnik.Ocitanja
	kvarovi   pomocnik.Kvarovi
	stadij    pomocnik.StadijKvara
	uzKvar    func(ctx context.Context, letve []models.GaugeSummary) []models.GaugeSummary
	odbacene  pomocnik.Odbacene
	krajnosti pomocnik.Krajnosti
	prognoze  pomocnik.Prognoze
	registri  pomocnik.IzvoriRegistara
	povijest  pomocnik.Povijest
	arhiva    func() pomocnik.NizoviArhive
	oznake    pomocnik.OznakeKvara
	profili   pomocnik.Profili
	propisi   pomocnik.Propisi
	racunalo  pomocnik.IzvoriRacunala
	prijave   pomocnik.Prijave
	upis      pomocnik.IzvoriUpisa
}

// alatiPomocnika su alati na popisu pomoćnika: osnovni, alati Očitanja,
// alati prognoze, alati Registara s Događanjima, povijest letve s
// uzdužnim profilom, Propisi, stanje računala, prijave s kukca i alati za
// upis (samo /mcp, ključ s upisom; test podmeće neispravan popis)
var alatiPomocnika = func(iz izvoriPomocnika, znanje *pomocnik.Znanje) []pomocnik.Alat {
	return slices.Concat(pomocnik.OsnovniAlati(pomocnik.Izvori{Ustroj: iz.ustroj, Moduli: iz.moduli, Znanje: znanje}),
		pomocnik.AlatiOcitanja(pomocnik.IzvoriOcitanja{Letve: iz.letve, Ocitanja: iz.ocitanja, Kvarovi: iz.kvarovi,
			Stadij: iz.stadij, UzKvar: iz.uzKvar, Odbacene: iz.odbacene, Krajnosti: iz.krajnosti, Ustroj: iz.ustroj, Moduli: iz.moduli}),
		pomocnik.AlatiPrognoze(pomocnik.IzvoriPrognoze{Letve: iz.letve, Prognoze: iz.prognoze, Obrana: &iz.registri,
			Skupine: skupineIz(iz.prognoze)}),
		pomocnik.AlatiRegistara(iz.registri),
		pomocnik.AlatiPovijesti(pomocnik.IzvoriPovijesti{Letve: iz.letve, Povijest: iz.povijest, Profili: iz.profili,
			Arhiva: iz.arhiva, Oznake: iz.oznake}),
		pomocnik.AlatiPropisa(pomocnik.IzvoriPropisa{Propisi: iz.propisi}),
		pomocnik.AlatiRacunala(iz.racunalo),
		pomocnik.AlatiPrijava(pomocnik.IzvoriPrijava{Prijave: iz.prijave}),
		pomocnik.AlatiUpisa(iz.upis))
}

// pokreniPomocnika otvara sjemenke.db, upiše u nju sjemenke i Pomoć ovog
// izdanja i složi servis s alatima. Kad sjemenke.db ne može otvoriti, to
// zapiše u dnevnik i vrati pomoćnika bez servisa: čvor radi dalje i bez
// njega.
func pokreniPomocnika(dbPath string, baza *sql.DB, iz izvoriPomocnika, izdanje string) *pomocnikCvora {
	put := filepath.Join(filepath.Dir(dbPath), "sjemenke.db")
	kljucevi := pomocnik.NoviKljucevi(baza)
	pomoc, err := webdatoteke.Files.ReadFile(predlozakPomoci)
	if err != nil {
		log.Printf("Pomoćnik nije pokrenut: Pomoć se ne čita: %v", err)
		return &pomocnikCvora{kljucevi: kljucevi}
	}
	znanje, err := pomocnik.PripremiZnanje(context.Background(), put, string(pomoc), izdanje)
	if err != nil {
		log.Printf("Pomoćnik nije pokrenut: sjemenke %s: %v", put, err)
		return &pomocnikCvora{kljucevi: kljucevi}
	}
	servis, err := pomocnik.Novi(pomocnik.Postavke{
		Alati:  alatiPomocnika(iz, znanje),
		Moduli: iz.moduli, Zapis: pomocnik.NoviZapisPoziva(baza)})
	if err != nil {
		log.Printf("Pomoćnik nije pokrenut: %v", err)
		return &pomocnikCvora{znanje: znanje, kljucevi: kljucevi}
	}
	return &pomocnikCvora{servis: servis, znanje: znanje, kljucevi: kljucevi,
		mcp: pomocnik.NoviMCP(servis, znanje, izdanje)}
}

// Web su vrata /mcp i ključevi za Profil; bez MCP-a /mcp javlja da
// pomoćnik nije pokrenut, a ključevi se i dalje vide i opozivaju
func (p *pomocnikCvora) Web() web.Pomocnik {
	w := web.Pomocnik{Kljucevi: p.kljucevi}
	if p.mcp != nil {
		w.MCP = p.mcp
	}
	return w
}

// Zatvori zatvara bazu sjemenki, kad je otvorena
func (p *pomocnikCvora) Zatvori() error {
	if p.znanje == nil {
		return nil
	}
	return p.znanje.Zatvori()
}

// nizoviServera je čitač arhive poslužitelja; nil dok arhiva nije otvorena.
// Čita se pri pozivu alata, jer se arhiva za rada programa zamijeni novom.
func nizoviServera(s *web.Server) func() pomocnik.NizoviArhive {
	return func() pomocnik.NizoviArhive {
		if a := s.Arhiva(); a != nil {
			return a
		}
		return nil
	}
}

// zadnjeIzdanjeServera je sat zadnjeg izdanja prognoze u bazi prognoza
// poslužitelja (false bez baze); čita se pri pozivu alata
func zadnjeIzdanjeServera(s *web.Server) func() (time.Time, bool, error) {
	return func() (time.Time, bool, error) { return s.Prognoze().ZadnjeIzdano() }
}

// skupineIz su skupine letava za compare_forecasts bez letve, kad ih izvor
// prognoza daje (web.PrognozePomocnika); inače nil
func skupineIz(p pomocnik.Prognoze) pomocnik.SkupineTudih {
	if s, ok := p.(pomocnik.SkupineTudih); ok {
		return s
	}
	return nil
}
