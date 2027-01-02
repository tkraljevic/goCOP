package svjeza

import (
	"path/filepath"
	"strings"

	"gocop/internal/arhiva"
	"gocop/internal/kisomjeri"
)

// Slivovi nove mape letve po toku vode.
const (
	slivDrava = "drava"
	slivDunav = "dunav"
)

// slivZa je sliv u koji se ulažu nizovi letve ili točke, a nova javlja da
// mapu tek treba napraviti. Prazan je kad nema što uložiti ili kad se nova
// mapa ne pravi (novaMapa).
func (u *Ulagac) slivZa(kljuc, sliv string, tocka bool, nizovi map[niz][]arhiva.Redak, iz *Ishod) (string, bool, error) {
	if len(nizovi) == 0 {
		return "", false, nil
	}
	if sliv != "" {
		return sliv, false, nil
	}
	s, err := u.novaMapa(kljuc, tocka, iz)
	return s, s != "", err
}

// novaMapa je sliv nove mape za letvu ili točku koja u stablu mape nema.
// Mapa se ne pravi za letvu ili točku s tuđom poviješću: kad je njezin niz
// u arhivi ovog računala stigao paketom s drugog računala ili kad mreža već
// ima njezin paket (Ulagac.UMrezi), jer bi gradnja iz nove mape potisnula
// tu povijest; takva ide u BezMape. Kad arhiva ima samo stari lokalno građen
// niz na ovom računalu, mapa se otvara uz upozorenje (NoveMapeSPovijescu), a
// pojedine zatečene nizove i dalje štiti bezZatecenih. Jedno ulaganje napravi
// najviše NajviseNovihMapa novih mapa, a ostale čekaju iduće (CekajuMapu).
//
// Sliv je samo ime mape i nijedan račun o njemu ne ovisi, ali mora biti
// predvidljiv: točka ide u sliv meteoroloških postaja, a letva po toku
// vode (slivPoToku).
func (u *Ulagac) novaMapa(kljuc string, tocka bool, iz *Ishod) (string, error) {
	tudja, lokalna, err := u.povijestLetve(kljuc)
	if err != nil {
		return "", err
	}
	switch {
	case tudja:
		iz.BezMape = append(iz.BezMape, kljuc)
		if tocka {
			iz.BezMapeTocaka++
		}
		return "", nil
	case len(iz.NoveMape) >= NajviseNovihMapa:
		iz.CekajuMapu = append(iz.CekajuMapu, kljuc)
		return "", nil
	}
	sliv, err := u.slivNoveMape(kljuc, tocka)
	if sliv != "" && lokalna {
		iz.NoveMapeSPovijescu = append(iz.NoveMapeSPovijescu, kljuc)
	}
	return sliv, err
}

// slivNoveMape bira sliv nove mape: meteorološki za točku, po toku vode za
// letvu.
func (u *Ulagac) slivNoveMape(kljuc string, tocka bool) (string, error) {
	if tocka {
		return kisomjeri.SlivStabla, nil
	}
	return u.slivPoToku(kljuc)
}

// povijestLetve javlja ima li letva ili točka tuđu povijest (paket s drugog
// računala u arhivi ili u mreži) te ima li u lokalnoj arhivi stari lokalni
// niz bez paketa.
func (u *Ulagac) povijestLetve(kljuc string) (tudja, lokalna bool, err error) {
	if u.Arhiva != nil {
		if tudja, lokalna, err = u.nizoviUArhivi(kljuc); err != nil || tudja {
			return tudja, lokalna, err
		}
	}
	if u.UMrezi == nil {
		return false, lokalna, nil
	}
	tudja, err = u.UMrezi(kljuc)
	return tudja, lokalna, err
}

// nizoviUArhivi provjerava u lokalnoj arhivi ima li letva primljen paket s
// drugog računala (tudja) ili lokalno građen niz (lokalna).
func (u *Ulagac) nizoviUArhivi(kljuc string) (tudja, lokalna bool, err error) {
	err = u.Arhiva.QueryRow(`SELECT
		EXISTS (SELECT 1 FROM primljena_izdanja WHERE letva = ?) OR EXISTS (SELECT 1 FROM nizovi WHERE letva = ? AND primljen <> ''),
		EXISTS (SELECT 1 FROM nizovi WHERE letva = ?)`, kljuc, kljuc, kljuc).Scan(&tudja, &lokalna)
	return tudja, lokalna, err
}

// bezZatecenih su nizovi koji se smiju uložiti. Niz koji u stablu još nema
// datoteku, a arhiva ovog računala niz istog imena već drži (npr. stigao
// je paketom), ne ulaže se: gradnja iz stabla svela bi ga na nove dane. Ide
// u iz.Zateceni, a ostali nizovi letve ili točke se ulože. Provjera ide
// pri svakom ulaganju, jer se niz kod izvora može pojaviti i kad mapa već
// postoji.
func (u *Ulagac) bezZatecenih(sliv string, nizovi map[niz][]arhiva.Redak, iz *Ishod) (map[niz][]arhiva.Redak, error) {
	out := make(map[niz][]arhiva.Redak, len(nizovi))
	for _, n := range poredani(nizovi) {
		zatecen, err := u.zatecen(sliv, n, iz)
		if err != nil {
			return nil, err
		}
		if !zatecen {
			out[n] = nizovi[n]
		}
	}
	return out, nil
}

// zatecen javlja da niz u stablu nema datoteku, a arhiva ga već drži; takav
// doda u iz.Zateceni.
func (u *Ulagac) zatecen(sliv string, n niz, iz *Ishod) (bool, error) {
	if u.Arhiva == nil {
		return false, nil
	}
	if ima, err := imaDatoteku(u.Koren, sliv, n); err != nil || ima {
		return false, err
	}
	var drzi bool
	err := u.Arhiva.QueryRow(`SELECT EXISTS (SELECT 1 FROM nizovi WHERE letva = ? AND izvor = ? AND velicina = ? AND vrsta = 'satni')`,
		n.letva, n.izvor, n.velicina).Scan(&drzi)
	if drzi {
		iz.Zateceni = append(iz.Zateceni, n.letva+" "+n.izvor+"/"+n.velicina)
	}
	return drzi, err
}

// imaDatoteku javlja ima li satni niz u mapi letve ili točke ijednu datoteku.
// Sliv i letva su iz stabla i baze; upis ih ionako provjerava (arhiva.Dopuni).
func imaDatoteku(koren, sliv string, n niz) (bool, error) {
	puts, err := arhiva.DatotekePoUzorku(filepath.Join(koren, sliv, n.letva),
		strings.Join([]string{n.letva, n.izvor, n.velicina, "satni"}, "_")+"_*.csv")
	return len(puts) > 0, err
}

// slivPoToku je sliv letve po registru vodotoka: drava kad njezina voda,
// lancem „ulijeva se u”, teče u Dravu, a inače dunav. Ide se po šifri
// vodotoka, jer isto ime nose dvije Karašice, a po imenu samo kad letva
// šifru nema i ime je jednoznačno.
func (u *Ulagac) slivPoToku(letva string) (string, error) {
	var sifra, ime string
	if err := u.Baza.QueryRow(`SELECT watercourse_code, watercourse FROM stations WHERE code = ?`, letva).
		Scan(&sifra, &ime); err != nil {
		return "", err
	}
	vode, err := u.vodotoci()
	if err != nil {
		return "", err
	}
	pocetak := sifra
	if _, ima := vode.poSifri[sifra]; !ima {
		pocetak = ime
	}
	if vode.uDravu(pocetak) {
		return slivDrava, nil
	}
	return slivDunav, nil
}

// vodotok je ime vodotoka i ono u što se ulijeva (šifra ili ime).
type vodotok struct{ ime, utok string }

// vodotoci su vodotoci iz registra po šifri, a šifre po imenu.
type vodotoci struct {
	poSifri map[string]vodotok
	poImenu map[string][]string
}

func (u *Ulagac) vodotoci() (vodotoci, error) {
	v := vodotoci{poSifri: map[string]vodotok{}, poImenu: map[string][]string{}}
	r, err := u.Baza.Query(`SELECT code, name, flows_into FROM watercourses`)
	if err != nil {
		return v, err
	}
	defer r.Close()
	for r.Next() {
		var sifra string
		var w vodotok
		if err := r.Scan(&sifra, &w.ime, &w.utok); err != nil {
			return v, err
		}
		v.poSifri[sifra] = w
		v.poImenu[w.ime] = append(v.poImenu[w.ime], sifra)
	}
	return v, r.Err()
}

// nadji je vodotok po šifri, a kad je nema, po imenu koje nosi samo jedan.
func (v vodotoci) nadji(ref string) (vodotok, bool) {
	if w, ima := v.poSifri[ref]; ima {
		return w, true
	}
	if s := v.poImenu[ref]; len(s) == 1 {
		return v.poSifri[s[0]], true
	}
	return vodotok{}, false
}

// uDravu javlja stiže li voda ref, idući lancem „ulijeva se u”, do Drave.
func (v vodotoci) uDravu(ref string) bool {
	vidjeno := map[string]bool{}
	for ref != "" && !vidjeno[ref] {
		vidjeno[ref] = true
		w, ima := v.nadji(ref)
		if !ima {
			return strings.EqualFold(ref, "Drava")
		}
		if strings.EqualFold(w.ime, "Drava") {
			return true
		}
		ref = w.utok
	}
	return false
}
