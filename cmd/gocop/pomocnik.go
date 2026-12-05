package main

import (
	"context"
	"database/sql"
	"log"
	"path/filepath"
	"slices"

	"gocop/internal/pomocnik"
	"gocop/internal/web"
	webdatoteke "gocop/web"
)

// pomocnikCvora je sloj alata pomoćnika na ovom čvoru: servis, baza
// sjemenki (sjemenke.db uz gocop.db), MCP poslužitelj nad njima, osobni
// ključevi (u gocop.db), kojima program s modelom ulazi na /mcp, i
// razgovor s Letvicom kad je uz bazu upisan model (pomocnik-model.json)
type pomocnikCvora struct {
	servis   *pomocnik.Servis
	znanje   *pomocnik.Znanje
	mcp      *pomocnik.MCP
	kljucevi *pomocnik.Kljucevi
	letvica  *pomocnik.Razgovor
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
	krajnosti pomocnik.Krajnosti
	prognoze  pomocnik.Prognoze
	registri  pomocnik.IzvoriRegistara
	povijest  pomocnik.Povijest
	profili   pomocnik.Profili
	propisi   pomocnik.Propisi
}

// alatiPomocnika su alati na popisu pomoćnika: osnovni, alati Očitanja,
// alati prognoze, alati Registara s Događanjima, povijest letve s
// uzdužnim profilom i Propisi (test podmeće neispravan popis)
var alatiPomocnika = func(iz izvoriPomocnika, znanje *pomocnik.Znanje) []pomocnik.Alat {
	return slices.Concat(pomocnik.OsnovniAlati(pomocnik.Izvori{Ustroj: iz.ustroj, Moduli: iz.moduli, Znanje: znanje}),
		pomocnik.AlatiOcitanja(pomocnik.IzvoriOcitanja{Letve: iz.letve, Ocitanja: iz.ocitanja, Kvarovi: iz.kvarovi,
			Krajnosti: iz.krajnosti, Ustroj: iz.ustroj, Moduli: iz.moduli}),
		pomocnik.AlatiPrognoze(pomocnik.IzvoriPrognoze{Letve: iz.letve, Prognoze: iz.prognoze}),
		pomocnik.AlatiRegistara(iz.registri),
		pomocnik.AlatiPovijesti(pomocnik.IzvoriPovijesti{Letve: iz.letve, Povijest: iz.povijest, Profili: iz.profili}),
		pomocnik.AlatiPropisa(pomocnik.IzvoriPropisa{Propisi: iz.propisi}))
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
		mcp: pomocnik.NoviMCP(servis, znanje, izdanje), letvica: letvicaCvora(servis, filepath.Dir(dbPath))}
}

// letvicaCvora je razgovor s Letvicom nad modelom upisanim uz bazu, ili nil
func letvicaCvora(servis *pomocnik.Servis, mapa string) *pomocnik.Razgovor {
	model := pomocnik.ModelCvora(mapa)
	if model == nil {
		return nil
	}
	log.Printf("Letvica je uključena: model %s", model.Naziv())
	return pomocnik.NoviRazgovor(servis, model, nil)
}

// Web su vrata /mcp, ključevi za Profil i razgovor s Letvicom; bez MCP-a /mcp javlja da
// pomoćnik nije pokrenut, a ključevi se i dalje vide i opozivaju
func (p *pomocnikCvora) Web() web.Pomocnik {
	w := web.Pomocnik{Kljucevi: p.kljucevi, Letvica: p.letvica}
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
