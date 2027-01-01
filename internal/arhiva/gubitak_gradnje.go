package arhiva

// Zaštita nizova primljenih paketom pri gradnji arhive iz lokalnih datoteka.
//
// Računalo koje arhivu prima paketima zna u stablu imati starije datoteke
// letve. Bez ove provjere gradnja (pri uvozu drugog niza, krivulje ili pri
// ulaganju) obrisala bi novije dijelove iz paketa i upisala samo staro iz
// lokalnih datoteka. Usporedba koristi isti izračun gubitka kao ugradnja
// paketa (nestaje, NajviseZaredom): kad bi iz primljenog niza nestala rupa
// dulja od dopuštene, gradnja jedne letve staje prije ikakve izmjene u bazi,
// a puna gradnja takvu letvu preskoči i ostavi u arhivi kakva jest, složi
// ostale te na kraju vrati grešku s popisom preskočenih letvi. Izričito
// zamijenjeni nizovi smiju biti kraći.

import (
	"database/sql"
	"errors"
	"fmt"
	"io"
	"maps"
	"slices"
	"strings"

	"gocop/internal/models"
)

// najvisePreskocenih je koliko naziva preskočenih letvi stane u poruku greške
// prije sažetka „i još N”.
const najvisePreskocenih = 5

// ZamjenaNiza označava niz koji je operater izričito zamijenio novom
// datotekom, pa pri gradnji smije imati manje očitanja nego primljeni paket.
type ZamjenaNiza struct {
	Letva, Izvor, Velicina, Vrsta string
}

// IzgradiUzZamjenu gradi arhivu kao Izgradi, dopuštajući da izričito
// zamijenjeni nizovi imaju manje očitanja nego u primljenom paketu; svi
// ostali primljeni nizovi ostaju zaštićeni.
func IzgradiUzZamjenu(koren, baza, samo string, zapisi io.Writer, zamjene ...ZamjenaNiza) (Izvjestaj, error) {
	return izgradi(koren, baza, samo, zapisi, zamjene)
}

// preskoceneGradnje pamti letve koje je puna gradnja preskočila jer bi im
// starije lokalne datoteke odnijele očitanja iz primljenog paketa.
type preskoceneGradnje struct {
	skup    map[string]bool
	imena   []string
	gubitak Gubitak
}

// dodaj bilježi preskočenu letvu i pribraja njezin gubitak ukupnom gubitku.
func (p *preskoceneGradnje) dodaj(letva string, g Gubitak) {
	if p.skup == nil {
		p.skup = map[string]bool{}
	}
	p.skup[letva] = true
	p.imena = append(p.imena, letva)
	p.gubitak.Ocitanja += g.Ocitanja
	if p.gubitak.Od.IsZero() || g.Od.Before(p.gubitak.Od) {
		p.gubitak.Od = g.Od
	}
	if g.Do.After(p.gubitak.Do) {
		p.gubitak.Do = g.Do
	}
}

// greska vraća grešku s popisom preskočenih letvi ili nil ako nijedna nije
// preskočena.
func (p preskoceneGradnje) greska() error {
	if len(p.imena) == 0 {
		return nil
	}
	n := len(p.imena)
	poruka := fmt.Sprintf("%s %d %s sa starijim datotekama od primljenog paketa: %s. "+
		"Dopuni datoteke ili pri uvozu niza izričito odaberi zamjenu",
		models.UzBrojHR(n, "preskočena je", "preskočene su", "preskočeno je"),
		n, models.UzBrojHR(n, "letva", "letve", "letvi"), popisPreskocenih(p.imena))
	return GreskaGubitka{Gubitak: p.gubitak, Poruka: poruka}
}

// popisPreskocenih nabraja najviše najvisePreskocenih naziva letvi, a ostatak
// sažima kao „i još N”.
func popisPreskocenih(imena []string) string {
	if len(imena) <= najvisePreskocenih {
		return strings.Join(imena, ", ")
	}
	return fmt.Sprintf("%s i još %d", strings.Join(imena[:najvisePreskocenih], ", "), len(imena)-najvisePreskocenih)
}

// preskociLetvu javlja treba li korak gradnje preskočiti letvu jer se gradi
// samo jedna druga ili je letva preskočena zbog starijih datoteka.
func preskociLetvu(samo, letva string, preskocene map[string]bool) bool {
	return (samo != "" && letva != samo) || preskocene[letva]
}

// bezPreskocenihPromjena izbacuje retke promjena kote nule za preskočene letve.
func bezPreskocenihPromjena(upisi [][]any, preskocene map[string]bool) [][]any {
	if len(preskocene) == 0 {
		return upisi
	}
	var out [][]any
	for _, u := range upisi {
		if !preskocene[u[0].(string)] {
			out = append(out, u)
		}
	}
	return out
}

// bezPreskocenihParova izbacuje parove za spajanje koji pripadaju preskočenim
// letvama, da im postojeći spoj ostane netaknut.
func bezPreskocenihParova(parovi []parSpoja, preskocene map[string]bool) []parSpoja {
	if len(preskocene) == 0 {
		return parovi
	}
	var out []parSpoja
	for _, p := range parovi {
		if !preskocene[p.letva] {
			out = append(out, p)
		}
	}
	return out
}

// bezSirotana izbacuje sirotane preskočenih letvi iz izvještaja gradnje.
func (p preskoceneGradnje) bezSirotana(s []Sirotan) []Sirotan {
	if len(p.skup) == 0 {
		return s
	}
	var out []Sirotan
	for _, x := range s {
		if !p.skup[x.Letva] {
			out = append(out, x)
		}
	}
	return out
}

// ukloniNizoveLetve uklanja iz popisa sve nizove letve koju puna gradnja
// preskače.
func ukloniNizoveLetve(nizovi map[string]*niz, letva string) {
	for k, n := range nizovi {
		if n.letva == letva {
			delete(nizovi, k)
		}
	}
}

// pripremiGradnjuNizova čita popis kvarova i prije ikakvog upisa u arhivu
// provjerava bi li slaganje iz lokalnih datoteka odnijelo očitanja iz
// primljenog paketa.
func pripremiGradnjuNizova(db *sql.DB, koren, samo string, nizovi map[string]*niz, nedostupni map[string]bool, zamjene []ZamjenaNiza, zapisi io.Writer) (map[string][]pravilo, preskoceneGradnje, error) {
	if len(nizovi) == 0 {
		return nil, preskoceneGradnje{}, nil
	}
	javi(zapisi, "čitam popis kvarova", 0, 0)
	kvarovi, err := kvaroviGradnje(db, koren, nizovi, nedostupni)
	if err != nil {
		return nil, preskoceneGradnje{}, err
	}
	preskocene, err := provjeriGubitakGradnje(db, samo, nizovi, kvarovi, zamjene, zapisi)
	if err != nil {
		return nil, preskocene, err
	}
	if len(nizovi) == 0 {
		return nil, preskocene, preskocene.greska()
	}
	return kvarovi, preskocene, nil
}

// provjeriGubitakGradnje provjerava svaku letvu koja se gradi: pri gradnji
// jedne letve staje na gubitku, a pri punoj gradnji preskače takve letve i
// uklanja njihove nizove iz gradnje.
func provjeriGubitakGradnje(db Izvrsitelj, samo string, nizovi map[string]*niz, kvarovi map[string][]pravilo, zamjene []ZamjenaNiza, zapisi io.Writer) (preskoceneGradnje, error) {
	izuzece := skupZamjena(zamjene)
	var preskocene preskoceneGradnje
	for _, letva := range letveNizova(nizovi) {
		err := provjeriGubitakLetve(db, letva, nizovi, kvarovi[letva], izuzece)
		if err == nil {
			continue
		}
		var gg GreskaGubitka
		if samo != "" || !errors.As(err, &gg) {
			return preskocene, err
		}
		preskocene.dodaj(letva, gg.Gubitak)
		ukloniNizoveLetve(nizovi, letva)
		_, _ = fmt.Fprintf(zapisi, "  preskačem letvu %s: %v\n", letva, err) // ispis gradnje nije bitan za ishod
	}
	return preskocene, nil
}

// skupZamjena pretvara izričite zamjene u skup (letva, skupina niza).
func skupZamjena(zamjene []ZamjenaNiza) map[letvaSkupina]bool {
	out := make(map[letvaSkupina]bool, len(zamjene))
	for _, z := range zamjene {
		out[letvaSkupina{z.Letva, skupinaZa(z.Izvor, z.Velicina, z.Vrsta)}] = true
	}
	return out
}

// letveNizova vraća poredane jedinstvene šifre letvi iz popisa nizova.
func letveNizova(nizovi map[string]*niz) []string {
	m := map[string]bool{}
	for _, n := range nizovi {
		m[n.letva] = true
	}
	return slices.Sorted(maps.Keys(m))
}

// provjeriGubitakLetve uspoređuje primljene skupine letve u arhivi s onim što
// bi gradnja upisala iz lokalnih datoteka (i zadržala netaknuto u arhivi).
func provjeriGubitakLetve(db Izvrsitelj, letva string, nizovi map[string]*niz, kv []pravilo, izuzece map[letvaSkupina]bool) error {
	primljene, err := primljeneSkupineLetve(db, letva, nizovi, izuzece)
	if err != nil || len(primljene) == 0 {
		return err
	}
	imamo, stize, err := vremenaPrimljenih(db, letva, nizovi, primljene)
	if err != nil {
		return fmt.Errorf("očitanja letve %s u arhivi: %w", letva, err)
	}
	if err := dodajVremenaStabla(stize, letva, nizovi, kv, primljene); err != nil {
		return err
	}
	if g := nestaje(imamo.sredi(), stize.sredi(), false); g.Ima() {
		return greskaGubitkaGradnje(letva, g)
	}
	return nil
}

// greskaGubitkaGradnje slaže GreskaGubitka s jasnom porukom zašto se letva ne
// slaže iznova iz starijih lokalnih datoteka.
func greskaGubitkaGradnje(letva string, g Gubitak) error {
	poruka := fmt.Sprintf("letva %s se ne slaže iznova jer bi nestalo %d %s iz primljenog paketa (%s). "+
		"Datoteke na ovom računalu su starije — dopuni ih ili pri uvozu niza izričito odaberi zamjenu",
		letva, g.Ocitanja, models.UzBrojHR(g.Ocitanja, "očitanje", "očitanja", "očitanja"), g.Razdoblje(Zagreb))
	return GreskaGubitka{Gubitak: g, Poruka: poruka}
}

// skupineUStabluLetve vraća osnovne skupine nizova letve koji se grade iz stabla.
func skupineUStabluLetve(nizovi map[string]*niz, letva string) map[skupinaNiza]bool {
	out := map[skupinaNiza]bool{}
	for _, n := range nizovi {
		if n.letva == letva && !izvedeni(n.izvor) {
			out[skupinaZa(n.izvor, n.velicina, n.vrsta)] = true
		}
	}
	return out
}

// primljeneSkupineLetve vraća skupine letve koje su u arhivu stigle paketom,
// nisu poslije građene ovdje, a sada se grade iz stabla bez izričite zamjene.
func primljeneSkupineLetve(db Izvrsitelj, letva string, nizovi map[string]*niz, izuzece map[letvaSkupina]bool) (map[skupinaNiza]bool, error) {
	uStablu := skupineUStabluLetve(nizovi, letva)
	rows, err := db.Query(`SELECT DISTINCT izvor, velicina, vrsta FROM nizovi
		WHERE letva = ? AND izvor <> 'spoj' AND izvor NOT LIKE '%`+NastavakIspravljeno+`'
		AND primljen <> '' AND primljen = osvjezeno`, letva)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[skupinaNiza]bool{}
	for rows.Next() {
		var izvor, velicina, vrsta string
		if err := rows.Scan(&izvor, &velicina, &vrsta); err != nil {
			return nil, err
		}
		k := skupinaZa(izvor, velicina, vrsta)
		if uStablu[k] && !izuzece[letvaSkupina{letva, k}] {
			out[k] = true
		}
	}
	return out, rows.Err()
}

// vremenaPrimljenih čita vremena očitanja letve za skupine primljene paketom:
// sva vremena idu u imamo, a u ostaje vremena nizova kojih nema u nizovi pa
// ih gradnja ostavlja netaknute u arhivi.
func vremenaPrimljenih(db Izvrsitelj, letva string, nizovi map[string]*niz, primljene map[skupinaNiza]bool) (vremenaSkupina, vremenaSkupina, error) {
	rows, err := db.Query(`SELECT n.izvor, n.velicina, n.vrsta, o.vrijeme
		FROM nizovi n JOIN ocitanja o ON o.niz = n.id WHERE n.letva = ?`, letva)
	if err != nil {
		return nil, nil, err
	}
	defer rows.Close()
	imamo, ostaje := vremenaSkupina{}, vremenaSkupina{}
	for rows.Next() {
		var izvor, velicina, vrsta string
		var t int64
		if err := rows.Scan(&izvor, &velicina, &vrsta, &t); err != nil {
			return nil, nil, err
		}
		dodajPrimljenoVrijeme(imamo, ostaje, letva, izvor, velicina, vrsta, t, nizovi, primljene)
	}
	return imamo, ostaje, rows.Err()
}

// dodajPrimljenoVrijeme raspoređuje jedno očitanje iz arhive u imamo i, kad
// gradnja taj niz ne dira, u ostaje.
func dodajPrimljenoVrijeme(imamo, ostaje vremenaSkupina, letva, izvor, velicina, vrsta string, t int64, nizovi map[string]*niz, primljene map[skupinaNiza]bool) {
	if izvedeni(izvor) || !primljene[skupinaZa(izvor, velicina, vrsta)] {
		return
	}
	imamo.dodaj(izvor, velicina, vrsta, t)
	if nizovi[kljucNiza(letva, izvor, velicina, vrsta)] == nil {
		ostaje.dodaj(izvor, velicina, vrsta, t)
	}
}

// dodajVremenaStabla čita lokalne datoteke nizova letve iz zaštićenih skupina
// bez izmjene samih nizova i dodaje njihova vremena u stize.
func dodajVremenaStabla(stize vremenaSkupina, letva string, nizovi map[string]*niz, kv []pravilo, primljene map[skupinaNiza]bool) error {
	odvojeni := map[string][]zapis{}
	for _, k := range redGradnje(nizovi) {
		n := nizovi[k]
		if n.letva != letva || !primljene[skupinaZa(n.izvor, n.velicina, n.vrsta)] {
			continue
		}
		if err := dodajVremenaNiza(stize, n, kv, odvojeni); err != nil {
			return fmt.Errorf("%s: %w", k, err)
		}
	}
	return nil
}

// dodajVremenaNiza čita kopiju jednog niza i dodaje njegova vremena u stize,
// a odvojene kvarove predaje njegovu nizu -kvar u mapi odvojeni.
func dodajVremenaNiza(stize vremenaSkupina, n *niz, kv []pravilo, odvojeni map[string][]zapis) error {
	k := kljucNiza(n.letva, n.izvor, n.velicina, n.vrsta)
	kopija := *n
	kopija.pravila, kopija.losi, kopija.odvojeni = kv, nil, odvojeni[k]
	if jeKvar(kopija.izvor) && len(kopija.datoteke) == 0 && len(kopija.odvojeni) == 0 {
		return nil
	}
	dobri, _, err := procitajNiz(&kopija)
	if err != nil {
		return err
	}
	for _, z := range dobri {
		stize.dodaj(n.izvor, n.velicina, n.vrsta, z.t)
	}
	if len(kopija.losi) > 0 {
		kk := kljucNiza(n.letva, n.izvor+nastavakKvara, n.velicina, n.vrsta)
		odvojeni[kk] = append(odvojeni[kk], kopija.losi...)
	}
	return nil
}
