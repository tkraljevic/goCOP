package arhiva

// Zaštita nizova primljenih paketom pri gradnji arhive iz lokalnih datoteka.
//
// Računalo koje arhivu prima paketima zna u stablu imati starije datoteke
// letve. Bez ove provjere gradnja (pri uvozu drugog niza, krivulje ili pri
// ulaganju) obrisala bi novije dijelove iz paketa i upisala samo staro iz
// lokalnih datoteka. Usporedba koristi isti izračun gubitka kao ugradnja
// paketa (nestaje, NajviseZaredom): kad bi iz primljenog niza nestala rupa
// dulja od dopuštene, gradnja staje prije ikakve izmjene u bazi, osim za
// nizove koje je operater izričito zamijenio.

import (
	"database/sql"
	"fmt"
	"io"
	"maps"
	"slices"

	"gocop/internal/models"
)

// ZamjenaNiza označava niz koji je operater izričito zamijenio novom
// datotekom, pa pri gradnji smije imati manje očitanja nego primljeni paket.
type ZamjenaNiza struct {
	Letva, Izvor, Velicina, Vrsta string
}

// IzgradiUzZamjenu gradi arhivu kao Izgradi, dopuštajući da izričito
// zamijenjeni nizovi imaju manje očitanja nego u primljenom paketu; svi
// ostali primljeni nizovi ostaju zaštićeni.
func IzgradiUzZamjenu(koren, baza, samo string, zapisi io.Writer, zamjene ...ZamjenaNiza) (Izvjestaj, error) {
	if len(zamjene) == 0 {
		return Izgradi(koren, baza, samo, zapisi)
	}
	if zapisi == nil {
		zapisi = io.Discard
	}
	return Izgradi(koren, baza, samo, pisacZamjena{Writer: zapisi, zamjene: zamjene})
}

// pisacZamjena prenosi izričite zamjene nizova kroz zapise u Izgradi, a čuva
// i javljanje koraka (Javljac).
type pisacZamjena struct {
	io.Writer
	zamjene []ZamjenaNiza
}

// Korak prosljeđuje napredak izvornom pisaču ako prima korake.
func (p pisacZamjena) Korak(sto string, gotovo, ukupno int) {
	javi(p.Writer, sto, gotovo, ukupno)
}

// zamjeneIzPisca vadi popis izričito zamijenjenih nizova kad je gradnja
// pozvana kroz IzgradiUzZamjenu.
func zamjeneIzPisca(w io.Writer) []ZamjenaNiza {
	if p, ok := w.(pisacZamjena); ok {
		return p.zamjene
	}
	return nil
}

// pripremiGradnjuNizova čita popis kvarova i prije ikakvog upisa u arhivu
// provjerava bi li slaganje iz lokalnih datoteka odnijelo očitanja iz
// primljenog paketa.
func pripremiGradnjuNizova(db *sql.DB, koren string, nizovi map[string]*niz, nedostupni map[string]bool, zapisi io.Writer) (map[string][]pravilo, error) {
	if len(nizovi) == 0 {
		return nil, nil
	}
	javi(zapisi, "čitam popis kvarova", 0, 0)
	kvarovi, err := kvaroviGradnje(db, koren, nizovi, nedostupni)
	if err != nil {
		return nil, err
	}
	return kvarovi, provjeriGubitakGradnje(db, nizovi, kvarovi, zamjeneIzPisca(zapisi))
}

// provjeriGubitakGradnje provjerava svaku letvu koja se gradi i staje na prvoj
// kod koje bi lokalne datoteke odnijele očitanja iz primljenog paketa.
func provjeriGubitakGradnje(db Izvrsitelj, nizovi map[string]*niz, kvarovi map[string][]pravilo, zamjene []ZamjenaNiza) error {
	izuzece := skupZamjena(zamjene)
	for _, letva := range letveNizova(nizovi) {
		if err := provjeriGubitakLetve(db, letva, nizovi, kvarovi[letva], izuzece); err != nil {
			return err
		}
	}
	return nil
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
