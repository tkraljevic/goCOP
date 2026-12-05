package main

import (
	"context"
	"fmt"
	"os"
	"os/signal"
	"path/filepath"
	"runtime"
	"sync"
	"syscall"
	"time"

	"github.com/gogpu/systray"

	"gocop/internal/ikona"
	"gocop/internal/postava"
)

// traka je ikona u traci s izbornikom; sva logika je u internal/postava
type traka struct {
	p          *postava.Postava
	t          *systray.SystemTray
	instaliran bool // Postava stoji u mapi instalacije (ne proba iz mape gradnje)
	ctx        context.Context
	izadji     func()

	status, otvori, prekidac, nadogradi, vrati, provjeri, priPrijavi *systray.MenuItem

	// prozori, obavijesti i otvaranje datoteka; test ih zamijeni da se
	// ništa ne otvara
	poruka     func(naslov, tekst string, greska bool)
	pitanje    func(naslov, tekst string) bool
	pokazi     func(cilj string) error
	obavijesti func(tekst string)

	mu           sync.Mutex
	ikonaZa      string // stanje za koje je ikona zadnji put nacrtana
	javljeno     string // izdanje o kojem je već stigla obavijest
	javljenoStar string // dopušteno starije izdanje o kojem je već stigla obavijest
	prvoOtvoreno bool   // stranica Postavljanje svježeg čvora već otvorena
}

func pokreniTraku(p *postava.Postava) {
	otkljucaj, vec, err := postava.Zakljucaj(p.M)
	if err != nil {
		p.Pisi("Zaključavanje: %v", err)
	}
	if vec {
		postava.Poruka(naslov, "goCOP Postava već radi: ikona je u traci uz sat.", false)
		return
	}
	p.Pisi("goCOP Postava %s pokrenuta (%s)", verzija, p.Exe)
	p.PrviPutUzUslugu()

	ctx, cancel := context.WithCancel(context.Background())
	tr := &traka{p: p, ctx: ctx, instaliran: filepath.Base(filepath.Dir(p.Exe)) == postava.ImeMapePostave,
		poruka: postava.Poruka, pitanje: postava.Pitanje, pokazi: postava.Otvori}
	var jednom sync.Once
	tr.izadji = func() {
		jednom.Do(func() {
			p.Izlaz()
			cancel()
			otkljucaj()
			tr.t.Remove()
			os.Exit(0)
		})
	}

	tr.t = systray.New()
	tr.obavijesti = func(tekst string) { tr.t.ShowNotification("goCOP", tekst) }
	tr.t.SetMenu(tr.izbornik()).SetTooltip("goCOP").Show()
	tr.t.OnDoubleClick(tr.otvoriPlocu)
	tr.osvjezi()
	p.NaPromjenu(tr.osvjezi)

	// macOS i Linux: -zaustavi i deinstalacija šalju SIGTERM
	sig := make(chan os.Signal, 1)
	signal.Notify(sig, syscall.SIGTERM, os.Interrupt)
	go func() { <-sig; tr.izadji() }()

	go p.Prati(ctx)
	go tr.pocetak()
	if err := tr.t.Run(); err != nil {
		p.Pisi("Traka: %v", err)
	}
	tr.izadji()
}

func (tr *traka) izbornik() *systray.Menu {
	m := systray.NewMenu()
	tr.status = m.Add("goCOP", nil)
	tr.status.SetDisabled(true)
	m.AddSeparator()
	tr.otvori = m.Add("Otvori goCOP", tr.otvoriPlocu)
	tr.prekidac = m.Add("Zaustavi", func() { go tr.prekidacKlik() })
	m.AddSeparator()
	tr.nadogradi = m.Add("Nema novijeg izdanja", func() { go tr.nadogradiKlik() })
	// systray stavku ne zna sakriti, pa bez dopuštenja stoji isključena
	tr.vrati = m.Add(bezStarijeg, uPozadini(tr.vratiKlik))
	tr.provjeri = m.Add("Provjeri nadogradnje", func() { go tr.provjeriKlik() })
	m.AddSeparator()
	if !tr.p.UslugaSustava() {
		// mapu podataka usluge (/var/lib/gocop) smije čitati samo korisnik gocop
		m.Add("Otvori mapu s podacima", func() { _ = postava.Otvori(tr.p.M.Podaci) })
	}
	m.Add("Dnevnik programa", func() { go tr.dnevnikCvora() })
	ukljuceno, _ := postava.PriPrijavi(tr.p.Exe)
	tr.priPrijavi = m.AddCheckbox("Pokreni pri prijavi", ukljuceno, func() { go tr.priPrijaviKlik() })
	m.Add("O programu", func() { go tr.oProgramu() })
	if runtime.GOOS == "windows" {
		m.Add("Ukloni goCOP…", func() { go tr.ukloniKlik() })
	}
	m.AddSeparator()
	m.Add("Izlaz", func() { go tr.izadji() })
	return m
}

// pocetak: popravi unose instalacije, preuzmi goCOP ako ga nema, pa ga pokreni
func (tr *traka) pocetak() {
	p := tr.p
	if tr.instaliran {
		if ukljuceno, ispravno := postava.PriPrijavi(p.Exe); ukljuceno && !ispravno {
			// unos pokazuje na staru putanju (npr. premještena instalacija)
			if err := postava.UkljuciPriPrijavi(p.Exe); err == nil {
				p.Pisi("Pokretanje pri prijavi popravljeno na %s", p.Exe)
			}
		}
		if !postava.UPutu(p.M.Program) {
			if err := postava.DodajUPut(p.M.Program); err != nil {
				p.Pisi("PATH: %v", err)
			}
		}
	}
	if p.UslugaSustava() {
		// uslugu pali systemd pri pokretanju računala; ako ju je netko
		// zaustavio, to je bila njegova odluka, pa se pri prijavi ne pali
		// i ne traži lozinka
		return
	}
	if !p.Cvor.Instaliran() {
		tr.preuzmi()
		return
	}
	if err := p.Cvor.Pokreni(); err != nil {
		p.Pisi("Pokretanje čvora: %v", err)
		tr.poruka(naslov, "goCOP se ne može pokrenuti: "+err.Error(), true)
	}
}

// preuzmi dohvaća prvo izdanje goCOP-a kad ga još nema
func (tr *traka) preuzmi() {
	p := tr.p
	if err := p.Provjeri(tr.ctx); err != nil {
		postava.Poruka(naslov, "goCOP još nije preuzet, a GitHub nije dostupan:\n"+err.Error()+
			"\n\nPokušaj kasnije: desni klik na ikonu → Preuzmi goCOP.", true)
		return
	}
	s := p.Stanje()
	if s.Novije == nil {
		postava.Poruka(naslov, "Na GitHubu još nema potpisanog izdanja goCOP-a za ovaj sustav.", true)
		return
	}
	if !postava.Pitanje(naslov, fmt.Sprintf("goCOP još nije preuzet. Preuzeti izdanje %s sada?", s.Novije.Verzija)) {
		return
	}
	if _, err := p.Nadogradi(tr.ctx); err != nil {
		postava.Poruka(naslov, "Preuzimanje nije uspjelo: "+err.Error(), true)
		return
	}
	if err := p.Cvor.Pokreni(); err != nil {
		postava.Poruka(naslov, "goCOP se ne može pokrenuti: "+err.Error(), true)
	}
}

func (tr *traka) otvoriPlocu() {
	s := tr.p.Stanje()
	if s.Cvor != postava.Radi {
		return
	}
	_ = postava.Otvori(postava.AdresaPloce(s.Port))
}

func (tr *traka) prekidacKlik() {
	p := tr.p
	switch p.Stanje().Cvor {
	case postava.NijeInstaliran:
		tr.preuzmi()
	case postava.Zaustavljen, postava.Pao:
		if err := p.Cvor.Pokreni(); err != nil {
			postava.Poruka(naslov, "goCOP se ne može pokrenuti: "+err.Error(), true)
		}
	default:
		tr.zaustavi()
	}
}

// pitanjeZaustavi: usluga sustava radi za cijeli ured, pa se prije
// zaustavljanja pita
const pitanjeZaustavi = "Zaustaviti goCOP?\n\ngoCOP na ovom računalu radi kao usluga sustava. Dok je zaustavljen, ne razmjenjuje podatke s drugim računalima i nitko ga u uredu ne može otvoriti u pregledniku.\n\nZa zaustavljanje treba lozinka administratora."

// zaustavi gasi čvor; uslugu sustava tek kad korisnik potvrdi
func (tr *traka) zaustavi() {
	if tr.p.UslugaSustava() && !tr.pitanje(naslov, pitanjeZaustavi) {
		return
	}
	if err := tr.p.Cvor.Zaustavi(30 * time.Second); err != nil {
		tr.poruka(naslov, err.Error(), true)
	}
}

// dnevnikCvora otvara dnevnik čvora; uz uslugu sustava Postava najprije
// zapiše zadnje redke dnevnika usluge
func (tr *traka) dnevnikCvora() {
	put, err := tr.p.DnevnikCvora(tr.ctx)
	if err != nil {
		tr.poruka(naslov, "Dnevnik programa se ne može prikazati: "+err.Error(), true)
		return
	}
	_ = tr.pokazi(put)
}

func (tr *traka) nadogradiKlik() {
	p := tr.p
	s := p.Stanje()
	if s.Novije == nil || s.Zauzeto != "" {
		return
	}
	if !postava.Pitanje(naslov, pitanjeNadogradnje(s)) {
		return
	}
	izd, err := p.Nadogradi(tr.ctx)
	if err != nil {
		postava.Poruka(naslov, "Nadogradnja nije uspjela:\n"+err.Error(), true)
		return
	}
	tr.t.ShowNotification("goCOP", "Nadograđeno na "+izd)
}

// pitanjeNadogradnje je pitanje prije nadogradnje na s.Novije
func pitanjeNadogradnje(s postava.Stanje) string {
	staro := s.Izdanje
	if staro == "" {
		staro = "trenutnog"
	}
	pitanje := fmt.Sprintf("Nadograditi goCOP s %s na %s?\n\n", staro, s.Novije.Verzija)
	if s.UslugaSustava {
		return pitanje + "goCOP radi kao usluga sustava, pa će se tražiti lozinka administratora. Usluga se nakratko zaustavlja, a baza se prije toga kopira u /var/lib/gocop/kopije. Postava (ova ikona) ostaje ista."
	}
	return pitanje + "Program se nakratko zaustavlja, a baza se prije toga kopira u mapu data\\kopije. Ako novo izdanje ne krene, vraća se prethodno."
}

// uPozadini je klik na stavku izbornika koji f pokrene u zasebnoj
// gorutini, da izbornik ne čeka
func uPozadini(f func()) func() { return func() { go f() } }

// bezStarijeg je natpis stavke za vraćanje dok starije izdanje nije dopušteno
const bezStarijeg = "Vrati na starije izdanje"

// vratiKlik postavlja starije izdanje koje je globalni administrator
// dopustio na čvoru, nakon potvrde
func (tr *traka) vratiKlik() {
	tr.p.OsvjeziZdravlje(tr.ctx) // dopuštenje je možda isteklo od zadnjeg kruga
	s := tr.p.Stanje()
	if s.Starije == "" || s.Zauzeto != "" {
		return
	}
	if !tr.pitanje(naslov, pitanjeVracanja(s)) {
		return
	}
	izd, err := tr.p.Vrati(tr.ctx)
	if err != nil {
		tr.poruka(naslov, "Vraćanje nije uspjelo:\n"+err.Error(), true)
		return
	}
	tr.obavijesti("Vraćeno na izdanje " + izd)
}

// pitanjeVracanja je pitanje prije vraćanja na s.Starije
func pitanjeVracanja(s postava.Stanje) string {
	odakle := ""
	if s.Izdanje != "" {
		odakle = " s " + s.Izdanje
	}
	pitanje := fmt.Sprintf("Vratiti goCOP%s na starije izdanje %s?\n\n"+
		"To je dopustio globalni administrator na stranici Ovo računalo i mreža. "+
		"Novije izdanje već je prilagodilo bazu sebi, pa starije možda neće raditi kako treba.\n\n", odakle, s.Starije)
	if s.UslugaSustava {
		return pitanje + "goCOP radi kao usluga sustava, pa će se tražiti lozinka administratora. Usluga se nakratko zaustavlja, a baza se prije toga kopira u /var/lib/gocop/kopije. Postava (ova ikona) ostaje ista."
	}
	return pitanje + "Program se nakratko zaustavlja, a baza se prije toga kopira u mapu data\\kopije. Ako starije izdanje ne krene, vraća se sadašnje."
}

// osvjeziVracanje: stavka za vraćanje uključena je samo dok vrijedi
// dopuštenje, a o novom dopuštenju stiže obavijest
func (tr *traka) osvjeziVracanje(s postava.Stanje) {
	if s.Starije == "" {
		tr.javljenoStar = ""
		tr.vrati.SetLabel(bezStarijeg)
		tr.vrati.SetDisabled(true)
		return
	}
	tr.vrati.SetLabel("Vrati na " + s.Starije)
	tr.vrati.SetDisabled(s.Zauzeto != "")
	if tr.javljenoStar != s.Starije {
		tr.javljenoStar = s.Starije
		tr.obavijesti("Globalni administrator dopustio je vraćanje na izdanje " + s.Starije + ". Vraćanje: desni klik na ikonu.")
	}
}

func (tr *traka) provjeriKlik() {
	p := tr.p
	if err := p.Provjeri(tr.ctx); err != nil {
		postava.Poruka(naslov, "Provjera nije uspjela:\n"+err.Error(), true)
		return
	}
	s := p.Stanje()
	if s.Novije != nil {
		tr.nadogradiKlik()
		return
	}
	poruka := "goCOP je najnovije izdanje."
	if s.Izdanje != "" {
		poruka = "goCOP " + s.Izdanje + " je najnovije izdanje."
	}
	if s.NovijaPostava != "" {
		poruka += "\n\nDostupna je nova Postava (" + s.NovijaPostava + "): " + s.StranicaPostave
	}
	postava.Poruka(naslov, poruka, false)
}

func (tr *traka) priPrijaviKlik() {
	ukljuceno, _ := postava.PriPrijavi(tr.p.Exe)
	var err error
	if ukljuceno {
		err = postava.IskljuciPriPrijavi()
	} else {
		err = postava.UkljuciPriPrijavi(tr.p.Exe)
	}
	if err != nil {
		postava.Poruka(naslov, err.Error(), true)
	}
	sad, _ := postava.PriPrijavi(tr.p.Exe)
	tr.priPrijavi.SetChecked(sad)
}

// ukloniKlik pokreće deinstalaciju, isto što i Aplikacije i značajke
func (tr *traka) ukloniKlik() {
	if !postava.Pitanje(naslov, "Ukloniti goCOP s ovog računala?\n\nProgram se zaustavlja, a njegove datoteke, prečaci i pokretanje pri prijavi se uklanjaju. Podaci (baza, postavke) ostaju, osim ako na kraju izričito potvrdi i njihovo brisanje.") {
		return
	}
	if err := postava.Deinstaliraj(); err != nil {
		postava.Poruka(naslov, err.Error(), true)
	}
}

func (tr *traka) oProgramu() {
	s := tr.p.Stanje()
	cvor := "nije preuzet"
	switch {
	case s.Izdanje != "":
		cvor = s.Izdanje + ", radi"
	case s.Cvor != postava.NijeInstaliran:
		if izd, err := postava.IzdanjeDatoteke(tr.ctx, tr.p.M.Gocop()); err == nil {
			cvor = izd + ", " + opisStanja(s)
		}
	}
	tekst := fmt.Sprintf("goCOP Postava %s\ngoCOP: %s\n\nMapa: %s", verzija, cvor, tr.p.M.Baza)
	if !s.ZadnjaProvjera.IsZero() {
		tekst += "\nZadnja provjera izdanja: " + s.ZadnjaProvjera.Format("2. 1. 2006. 15:04")
	}
	if s.NovijaPostava != "" {
		tekst += "\n\nDostupna je nova Postava (" + s.NovijaPostava + "): " + s.StranicaPostave
	}
	tekst += "\n\nIzdanja: https://github.com/tkraljevic/goCOP/releases\nLicenca: EUPL-1.2"
	postava.Poruka(naslov, tekst, false)
}

func opisStanja(s postava.Stanje) string {
	switch s.Cvor {
	case postava.Zaustavljen:
		return "zaustavljen"
	case postava.Pokrece:
		return "pokreće se"
	case postava.NeOdgovara:
		return "ne odgovara"
	case postava.Pao:
		return "pao je; vidi Dnevnik programa"
	case postava.Radi:
		return "radi"
	}
	return "nije preuzet"
}

// tekstStatusa je prvi redak izbornika i opis ikone, npr. „goCOP
// 0.0.35-alfa radi (usluga sustava)”
func tekstStatusa(s postava.Stanje) string {
	if s.Zauzeto != "" {
		return s.Zauzeto + "…"
	}
	status := "goCOP " + opisStanja(s)
	if s.Izdanje != "" {
		status = "goCOP " + s.Izdanje + " " + opisStanja(s)
	}
	if s.UslugaSustava {
		status += " (usluga sustava)"
	}
	return status
}

// osvjezi slaže izbornik, opis i ikonu prema stanju
func (tr *traka) osvjezi() {
	tr.mu.Lock()
	defer tr.mu.Unlock()
	s := tr.p.Stanje()

	status := tekstStatusa(s)
	tr.status.SetLabel(status)
	tr.t.SetTooltip(status)
	tr.otvori.SetDisabled(s.Cvor != postava.Radi)
	if s.Cvor == postava.Radi && !tr.prvoOtvoreno {
		tr.prvoOtvoreno = true
		if put := tr.p.PrvoOtvaranje(); put != "" {
			go func() { _ = postava.Otvori(postava.AdresaPloce(s.Port) + put) }()
		}
	}

	switch s.Cvor {
	case postava.NijeInstaliran:
		tr.prekidac.SetLabel("Preuzmi goCOP")
	case postava.Zaustavljen, postava.Pao:
		tr.prekidac.SetLabel("Pokreni")
	default:
		tr.prekidac.SetLabel("Zaustavi")
	}
	tr.prekidac.SetDisabled(s.Zauzeto != "")
	tr.provjeri.SetDisabled(s.Zauzeto != "")

	if s.Novije != nil {
		tr.nadogradi.SetLabel("Nadogradi na " + s.Novije.Verzija.String())
		tr.nadogradi.SetDisabled(s.Zauzeto != "")
		if tr.javljeno != s.Novije.Oznaka && s.Cvor != postava.NijeInstaliran {
			tr.javljeno = s.Novije.Oznaka
			tr.t.ShowNotification("goCOP", "Dostupno je izdanje "+s.Novije.Verzija.String()+". Nadogradnja: desni klik na ikonu.")
		}
	} else {
		tr.nadogradi.SetLabel("Nema novijeg izdanja")
		tr.nadogradi.SetDisabled(true)
	}
	tr.osvjeziVracanje(s)

	st := ikona.Stoji
	switch s.Cvor {
	case postava.Radi, postava.Pokrece:
		st = ikona.Radi
		if s.Novije != nil {
			st = ikona.Nadogradnja
		}
	case postava.NeOdgovara, postava.Pao:
		st = ikona.Greska
	}
	kljuc := fmt.Sprint(st)
	if kljuc != tr.ikonaZa {
		tr.ikonaZa = kljuc
		postaviIkonu(tr.t, st)
	}
}
