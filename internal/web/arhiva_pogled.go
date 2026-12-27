package web

import (
	"context"
	"log"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"

	"gocop/internal/arhiva"
	"gocop/internal/models"
	"gocop/internal/repository"
)

// ArhivaPogled je pregled povijesti iz arhive za jednu letvu: koje veličine
// postoje, koje godine, vrijednosti odabrane godine i graf.
//
// Stoji na historijatu letve, ne na očitanjima. Očitanja su operativa — ono
// što je danas upisano i po čemu se vodi obrana; arhiva je ono što je
// izmjereno prije nego što je program postojao. Kad je stajala na obje
// stranice, dvije su pokazivale različit „zadnji vodostaj" i nije bilo jasno
// koji vrijedi.
type ArhivaPogled struct {
	ArhVelicine     []string
	ArhVelicina     string
	ArhKorak        string
	ArhGodine       []int
	ArhGodina       int
	ArhMjesec       int    // 0 = cijela godina
	ArhRed          string // prazno = po vremenu; vrh/dno = po vrijednosti
	ArhNiz          []models.SpojenaVrijednost
	ArhChart        *Chart
	ArhChartUzak    *Chart
	ArhJedinica     string
	ArhSazetak      []models.SazetakVelicine
	ArhPager        Pager
	ArhPromjeneKote []models.PromjenaKote // zabilježena premještanja nule letve
	ArhIspravaka    int
	ArhBiljezaka    int
	ArhSada         *models.SpojenaVrijednost // zadnja vrijednost odabrane veličine
	ArhDecimala     int
	KoteZaArhivu    bool   // prikazuje li se uz vodostaj i apsolutna kota vode
	KotaSustav      string // u kojem visinskom sustavu
	ArhUpozorenje   string // poruka iznad tablice kad dio podataka (ispravci, bilješke, godine, sažetak) nije pročitan
}

// arhivaPoStranici je koliko se vrijednosti ispisuje odjednom. Trideset i
// jedan, a ne trideset: najduži mjesec tako stane na jednu stranicu, pa se
// zbog jednog jedinog dana ne mora listati.
const arhivaPoStranici = 31

// popuniArhivu puni pregled. Svaka vrijednost nosi izvor i odstupanje, pa se u
// tablici vidi odakle je koji redak.
func popuniArhivu(ctx context.Context, r *http.Request, a *repository.ArhivaRepository,
	isp *repository.IspravakRepository, bil *repository.BiljeskaRepository,
	p *ArhivaPogled, station *models.Station) {
	if a == nil || station == nil || station.Code == "" {
		return
	}
	dosezi, err := a.SpojDoseziZapamceni(ctx, station.Code)
	if err != nil || len(dosezi) == 0 {
		return
	}
	var nedostaje []string
	defer func() { p.ArhUpozorenje = porukaNeprocitanogArhiva(nedostaje) }()
	ucitajSazetakArhive(ctx, a, station.Code, p, &nedostaje)
	p.ArhPromjeneKote, _ = a.PromjeneKote(ctx, station.Code)

	vidjeno := map[string]bool{}
	for _, d := range dosezi {
		if !vidjeno[d.Velicina] {
			vidjeno[d.Velicina] = true
			p.ArhVelicine = append(p.ArhVelicine, d.Velicina)
		}
	}
	p.ArhVelicina = r.URL.Query().Get("v")
	if !vidjeno[p.ArhVelicina] {
		p.ArhVelicina = p.ArhVelicine[0]
	}
	p.ArhKorak = r.URL.Query().Get("korak")
	if p.ArhKorak != "satni" {
		p.ArhKorak = "dnevni"
	}
	p.ArhJedinica = models.JedinicaVelicine(p.ArhVelicina)
	p.ArhDecimala = decimalaVelicine(p.ArhVelicina)
	p.ArhSada, _ = a.SpojZadnje(ctx, station.Code, p.ArhVelicina, p.ArhKorak)
	if p.ArhVelicina == "vodostaj" && station.ImaKotuNule() {
		if k := station.Kote(0); len(k) > 0 {
			p.KoteZaArhivu, p.KotaSustav = true, k[0].Sustav
		}
	}

	ucitajGodineArhive(ctx, a, station.Code, p, &nedostaje)
	if g, err := strconv.Atoi(r.URL.Query().Get("god")); err == nil {
		p.ArhGodina = g
	}
	imaGodinu := false
	for _, g := range p.ArhGodine {
		if g == p.ArhGodina {
			imaGodinu = true
		}
	}
	if !imaGodinu && len(p.ArhGodine) > 0 {
		p.ArhGodina = p.ArhGodine[0]
	}
	if p.ArhGodina == 0 {
		return
	}
	// Mjesec sužava i popis i graf. Bez njega je razdoblje cijela godina.
	if m, err := strconv.Atoi(r.URL.Query().Get("mj")); err == nil && m >= 1 && m <= 12 {
		p.ArhMjesec = m
	}
	// Godina i mjesec režu se po našem vremenu, jednako kao u izvozu.
	od := time.Date(p.ArhGodina, 1, 1, 0, 0, 0, 0, models.Zagreb)
	do := od.AddDate(1, 0, 0).Add(-time.Second)
	if p.ArhMjesec > 0 {
		od = time.Date(p.ArhGodina, time.Month(p.ArhMjesec), 1, 0, 0, 0, 0, models.Zagreb)
		do = od.AddDate(0, 1, 0).Add(-time.Second)
	}
	switch r.URL.Query().Get("red") {
	case repository.PoNajvisem:
		p.ArhRed = repository.PoNajvisem
	case repository.PoNajnizem:
		p.ArhRed = repository.PoNajnizem
	}
	ukupno, _ := a.SpojBroj(ctx, station.Code, p.ArhVelicina, p.ArhKorak, od, do)
	p.ArhPager = pagerZa(r, "ap", ukupno, arhivaPoStranici)
	p.ArhNiz, _ = a.SpojRaspon(ctx, station.Code, p.ArhVelicina, p.ArhKorak,
		od, do, p.ArhPager.PerPage, p.ArhPager.Odmak(), p.ArhRed)
	ispravci := ucitajDodatkeNiza(ctx, a, isp, bil, station.Code, p, od, do, &nedostaje)

	// Graf crta cijelo razdoblje, ne samo prikazanu stranicu — inače bi se
	// mijenjao pri svakom listanju i ne bi značio ono što piše. Mjesec je
	// drugo: to je namjeran izbor razdoblja, pa ga graf slijedi.
	cijela, _ := a.SpojRaspon(ctx, station.Code, p.ArhVelicina, p.ArhKorak, od, do, 20000, 0, repository.PoVremenu)
	primijeniIspravke(cijela, ispravci)
	krivulje, _ := a.Krivulje(ctx, station.Code)
	p.ArhChart = crtajNiz(cijela, p.ArhVelicina, station, krivulje)
	p.ArhChartUzak = crtajNizUzak(cijela, p.ArhVelicina, station, krivulje)
}

func ucitajSazetakArhive(ctx context.Context, a *repository.ArhivaRepository, letva string,
	p *ArhivaPogled, nedostaje *[]string) {
	s, err := a.SazetakZapamcen(ctx, letva)
	if err != nil {
		log.Printf("historijat (%s): sažetak niza: %v", letva, err)
		*nedostaje = append(*nedostaje, "sažetak niza")
		return
	}
	p.ArhSazetak = s
}

func ucitajGodineArhive(ctx context.Context, a *repository.ArhivaRepository, letva string,
	p *ArhivaPogled, nedostaje *[]string) {
	koraci := []string{p.ArhKorak}
	if p.ArhKorak != "dnevni" {
		koraci = append(koraci, "dnevni")
	}
	for _, k := range koraci {
		godine, err := a.SpojGodine(ctx, letva, p.ArhVelicina, k)
		if err != nil {
			log.Printf("historijat (%s): popis godina: %v", letva, err)
			*nedostaje = append(*nedostaje, "popis godina")
			return
		}
		p.ArhKorak, p.ArhGodine = k, godine
		if len(godine) > 0 {
			return
		}
	}
}

func ucitajDodatkeNiza(ctx context.Context, a *repository.ArhivaRepository,
	isp *repository.IspravakRepository, bil *repository.BiljeskaRepository,
	letva string, p *ArhivaPogled, od, do time.Time, nedostaje *[]string) map[int64]models.ArhivaIspravak {
	ispravci, err := ispravciIz(ctx, isp, letva, p.ArhVelicina, p.ArhKorak, od, do)
	if err != nil {
		log.Printf("historijat (%s): ispravci: %v", letva, err)
		*nedostaje = append(*nedostaje, "ispravci")
	} else {
		p.ArhIspravaka = len(ispravci)
		primijeniIspravke(p.ArhNiz, ispravci)
	}
	popuniSkupine(ctx, a, p.ArhNiz)
	biljeske, err := biljeskeIz(ctx, bil, letva, p.ArhVelicina, p.ArhKorak, od, do)
	if err != nil {
		log.Printf("historijat (%s): bilješke: %v", letva, err)
		*nedostaje = append(*nedostaje, "bilješke")
	} else {
		p.ArhBiljezaka = len(biljeske)
		primijeniBiljeske(p.ArhNiz, biljeske)
	}
	return ispravci
}

func porukaNeprocitanogArhiva(nedostaje []string) string {
	if len(nedostaje) == 0 {
		return ""
	}
	tekst := "Trenutačno se ne daju pročitati: " + strings.Join(nedostaje, ", ") + "."
	if slices.Contains(nedostaje, "ispravci") {
		return tekst + " Prikazane vrijednosti možda ne sadrže upisane ispravke; osvježi stranicu i pokušaj ponovno."
	}
	return tekst + " Osvježi stranicu i pokušaj ponovno."
}

// natpisIspravljenog stoji u stupcu Odakle uz vodostaj ispravljen po ručnom.
const natpisIspravljenog = "ispravljeno po ručnom očitanju"

// popuniSkupine stavlja uz svaku vrijednost skupinu njezina izvora. Ljestvica
// od osam naziva bila je nečitljiva, a izmjereno je da fini poredak među
// dojavama ne odlučuje gotovo ništa — pa se ispisuju tri riječi, a puni naziv
// ostaje u opisu. Ispravljeni vodostaj umjesto skupine ima natpis da je
// ispravljen, da se to vidi i na mobitelu, gdje opisa nema.
func popuniSkupine(ctx context.Context, a *repository.ArhivaRepository, vals []models.SpojenaVrijednost) {
	if a == nil || len(vals) == 0 {
		return
	}
	redovi := a.RedoviIzvora(ctx)
	for i := range vals {
		if arhiva.JeIspravljeno(vals[i].Izvor) {
			vals[i].Skupina = natpisIspravljenog
			continue
		}
		red, ima := redovi[vals[i].Izvor]
		if !ima {
			red = 20
		}
		vals[i].Skupina = models.SkupinaIzvora(vals[i].Izvor, red)
	}
}

// biljeskeIz čita bilješke uz vrijednosti; bez pohrane vraća prazno bez greške,
// a kvar čitanja vraća pozivatelju kako bi stranica to mogla javiti.
func biljeskeIz(ctx context.Context, repo *repository.BiljeskaRepository,
	letva, velicina, korak string, od, do time.Time) (map[int64]models.ArhivaBiljeska, error) {
	if repo == nil {
		return nil, nil
	}
	return repo.ZaNiz(ctx, letva, velicina, korak, od, do)
}

// ispravciIz čita ispravke arhive; bez pohrane vraća prazno bez greške, a kvar
// čitanja vraća pozivatelju kako bi stranica to mogla javiti.
func ispravciIz(ctx context.Context, repo *repository.IspravakRepository,
	letva, velicina, korak string, od, do time.Time) (map[int64]models.ArhivaIspravak, error) {
	if repo == nil {
		return nil, nil
	}
	return repo.ZaNiz(ctx, letva, velicina, korak, od, do)
}
