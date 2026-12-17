package svjeza

import (
	"strings"

	"gocop/internal/arhiva"
	"gocop/internal/kisomjeri"
)

// Slivovi nove mape letve po toku vode.
const (
	slivDrava = "drava"
	slivDunav = "dunav"
)

// cekaMapu javlja čeka li letva ili točka bez mape iduće ulaganje, jer je
// ovo već napravilo NajviseNovihMapa novih mapa; takvu doda u CekajuMapu.
func (iz *Ishod) cekaMapu(kljuc, sliv string) bool {
	if sliv != "" || len(iz.NoveMape) < NajviseNovihMapa {
		return false
	}
	iz.CekajuMapu = append(iz.CekajuMapu, kljuc)
	return true
}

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
	s, err := u.novaMapa(kljuc, tocka, nizovi, iz)
	return s, s != "", err
}

// novaMapa je sliv nove mape za letvu ili točku koja u stablu mape nema.
// Mapa se ne pravi kad arhiva ovog računala već drži koji od nizova za
// ulaganje pod istim imenom: gradnja iz stabla svela bi taj niz na nove
// dane. Tada je sliv prazan, a letva ili točka ide u BezMape.
//
// Sliv je samo ime mape i nijedan račun o njemu ne ovisi, ali mora biti
// predvidljiv: ako arhiva već drži nizove letve ili točke (npr. stigle
// paketom), uzima se njihov sliv, da ista letva ne stoji u dvije mape.
// Inače točka ide u sliv meteoroloških postaja, a letva po toku vode
// (slivPoToku).
func (u *Ulagac) novaMapa(kljuc string, tocka bool, nizovi map[niz][]arhiva.Redak, iz *Ishod) (string, error) {
	isti, err := u.imaIstiNiz(kljuc, nizovi)
	if err != nil {
		return "", err
	}
	if isti {
		iz.BezMape = append(iz.BezMape, kljuc)
		if tocka {
			iz.BezMapeTocaka++
		}
		return "", nil
	}
	if sliv, err := u.slivUArhivi(kljuc); err != nil || sliv != "" {
		return sliv, err
	}
	if tocka {
		return kisomjeri.SlivStabla, nil
	}
	return u.slivPoToku(kljuc)
}

// imaIstiNiz javlja drži li arhiva ovog računala već koji od nizova za
// ulaganje, ili ispravljeni vodostaj njegova izvora, pod istim imenom
// (letva, izvor, veličina, vrsta).
func (u *Ulagac) imaIstiNiz(kljuc string, nizovi map[niz][]arhiva.Redak) (bool, error) {
	if u.Arhiva == nil {
		return false, nil
	}
	for n := range nizovi {
		var ima bool
		err := u.Arhiva.QueryRow(`SELECT EXISTS (SELECT 1 FROM nizovi WHERE letva = ? AND vrsta = 'satni'
			AND ((izvor = ? AND velicina = ?) OR (izvor = ? AND velicina = 'vodostaj')))`,
			kljuc, n.izvor, n.velicina, arhiva.Ispravljeni(n.izvor)).Scan(&ima)
		if err != nil || ima {
			return ima, err
		}
	}
	return false, nil
}

// slivUArhivi je sliv u kojem arhiva ovog računala drži nizove letve ili
// točke, prvi abecedom; prazan kad ih nema.
func (u *Ulagac) slivUArhivi(kljuc string) (string, error) {
	if u.Arhiva == nil {
		return "", nil
	}
	slivovi, err := stupac(u.Arhiva, `SELECT DISTINCT sliv FROM nizovi WHERE letva = ? ORDER BY sliv`, kljuc)
	for _, s := range slivovi {
		if arhiva.ProvjeriSliv(s) == nil {
			return s, err
		}
	}
	return "", err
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
