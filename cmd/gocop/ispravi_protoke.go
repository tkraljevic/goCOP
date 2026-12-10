package main

// Jednokratni ispravak krivo pročitanih protoka mađarskih letvi (Odluke
// (10. 12. 2026.)): gocop -ispravi-protoke <datoteka> [-upisi].
//
// Čitač vizugy.hu do #941 protok iznad 1.000 m³/s upisivao je kao cijeli
// broj ispod 20 („1 001,20” kao 1). Naredba takav protok zamjenjuje protokom
// s DanubeHIS-a za isti sat, a gdje ga nema, briše samo protok. Kad DanubeHIS
// za taj sat kaže manje od 1.000 m³/s, očitanje se ne dira: tada protok nije
// pročitan krivo na taj način. Bez -upisi samo ispiše broj sati po letvi; s
// -upisi upisuje verzijom u knjizi, pa ostala računala ispravak dobiju
// razmjenom. Pokreće se dok program ne radi, na jednom računalu.
//
// Datoteka je CSV s točkom sa zarezom i zaglavljem:
//
//	letva;od;do;danubehis
//
// letva je šifra iz registra, od i do datum (GGGG-MM-DD) ili datum sa satom
// po našem vremenu, a danubehis staza do Results.csv s DanubeHIS-a (stupci
// „Station code”, „Time (UTC)”, Q), apsolutna ili od mape datoteke; prazno
// znači da se protok samo briše. Stvarni protoci ne stoje u repozitoriju.

import (
	"context"
	"encoding/csv"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"gocop/internal/javnivodostaji"
	"gocop/internal/models"
	"gocop/internal/repository"
)

// stupciIspravkaProtoka je zaglavlje datoteke ispravka.
var stupciIspravkaProtoka = []string{"letva", "od", "do", "danubehis"}

// granicaPravogProtoka: protok s DanubeHIS-a ispod ovoga ne potvrđuje da je
// protok pročitan krivo (m³/s).
const granicaPravogProtoka = 1000

// biljeskaIspravkaProtoka stoji uz zamijenjeni protok.
const biljeskaIspravkaProtoka = "preračunat iz vodostaja krivuljom mađarske službe, s danubehis.org; " +
	"zamjenjuje protok s vizugy.hu pročitan krivo"

// letvaIspravka je jedan redak datoteke.
type letvaIspravka struct {
	letva     string
	od, do    time.Time
	danubehis string // staza do Results.csv; prazno: samo brisanje
}

// ishodIspravka je koliko je sati letve zamijenjeno, obrisano i ostavljeno.
type ishodIspravka struct {
	letva                         string
	zamjena, brisanje, ostavljeno int
}

// jednokratniIspravak je naredba koja jednom ispravlja preuzeta očitanja u
// bazi, dok program ne radi.
type jednokratniIspravak func(ctx context.Context, repo *repository.ReadingRepository, datoteka string, upisi bool, w io.Writer, sada time.Time) error

// ispravakOcitanja bira jednokratni ispravak iz zastavica: naziv za poruke,
// datoteku i naredbu; nil kad nijedan nije zadan.
func ispravakOcitanja(z zastavice) (string, string, jednokratniIspravak) {
	switch {
	case z.ispraviProtoke != "":
		return "Ispravak protoka", z.ispraviProtoke, ispraviProtoke
	case z.ukloniKvarove != "":
		return "Uklanjanje kvarova", z.ukloniKvarove, ukloniKvarove
	}
	return "", "", nil
}

// ispraviProtoke čita datoteku, nalazi krive protoke i ispisuje (ili upisuje)
// ispravak.
func ispraviProtoke(ctx context.Context, repo *repository.ReadingRepository, datoteka string, upisi bool, w io.Writer, sada time.Time) error {
	letve, err := citajIspravkeProtoka(datoteka, sada)
	if err != nil {
		return fmt.Errorf("%s: %w", datoteka, err)
	}
	var zamjene []repository.ZamjenaProtoka
	var ishodi []ishodIspravka
	for _, l := range letve {
		z, ish, err := zamjeneLetve(ctx, repo, l)
		if err != nil {
			return fmt.Errorf("%s: %w", l.letva, err)
		}
		zamjene = append(zamjene, z...)
		ishodi = append(ishodi, ish)
	}
	if upisi && len(zamjene) > 0 {
		err = repo.ZamijeniProtoke(ctx, zamjene, sada)
	}
	if err == nil {
		ispisiIspravkeProtoka(w, ishodi, upisi)
	}
	return err
}

// zamjeneLetve odluči za svaki krivi protok letve: zamjena, brisanje ili ništa.
func zamjeneLetve(ctx context.Context, repo *repository.ReadingRepository, l letvaIspravka) ([]repository.ZamjenaProtoka, ishodIspravka, error) {
	ish := ishodIspravka{letva: l.letva}
	dhis := map[int64]float64{}
	if l.danubehis != "" {
		var err error
		if dhis, err = citajProtokDanubeHIS(l.danubehis); err != nil {
			return nil, ish, err
		}
	}
	krivi, err := repo.KriviProtoci(ctx, l.letva, javnivodostaji.PodrijetloVizugy, l.od, l.do)
	if err != nil {
		return nil, ish, err
	}
	var out []repository.ZamjenaProtoka
	for _, k := range krivi {
		q, ima := dhis[k.Kad.Unix()]
		switch {
		case !ima:
			out = append(out, repository.ZamjenaProtoka{ID: k.ID})
			ish.brisanje++
		case q >= granicaPravogProtoka:
			out = append(out, repository.ZamjenaProtoka{ID: k.ID, Q: &q, Biljeska: biljeskaIspravkaProtoka})
			ish.zamjena++
		default:
			ish.ostavljeno++
		}
	}
	return out, ish, nil
}

// citajIspravkeProtoka čita popis letvi. Redak bez letve ili razdoblja je
// greška, a razdoblje ne smije završiti poslije sada.
func citajIspravkeProtoka(datoteka string, sada time.Time) ([]letvaIspravka, error) {
	f, err := os.Open(datoteka)
	if err != nil {
		return nil, err
	}
	defer f.Close() //nolint:errcheck // datoteka se samo čita
	cr := csv.NewReader(f)
	cr.Comma = ';'
	cr.FieldsPerRecord = -1
	sve, err := cr.ReadAll()
	if err != nil {
		return nil, err
	}
	zaglavlje := strings.Join(stupciIspravkaProtoka, ";")
	if len(sve) == 0 || strings.TrimPrefix(strings.Join(sve[0], ";"), "\ufeff") != zaglavlje {
		return nil, fmt.Errorf("prvi redak mora biti zaglavlje %s", zaglavlje)
	}
	var out []letvaIspravka
	for i, red := range sve[1:] {
		if strings.TrimSpace(strings.Join(red, "")) == "" {
			continue
		}
		l, err := letvaIzRetka(red, filepath.Dir(datoteka), sada)
		if err != nil {
			return nil, fmt.Errorf("redak %d: %w", i+2, err)
		}
		out = append(out, l)
	}
	if len(out) == 0 {
		return nil, fmt.Errorf("nema nijedne letve")
	}
	return out, nil
}

// letvaIzRetka čita jedan redak popisa.
func letvaIzRetka(red []string, mapa string, sada time.Time) (letvaIspravka, error) {
	polje := func(i int) string {
		if i < len(red) {
			return strings.TrimSpace(red[i])
		}
		return ""
	}
	l := letvaIspravka{letva: polje(0), danubehis: polje(3)}
	if l.letva == "" {
		return l, fmt.Errorf("nema šifre letve")
	}
	var err error
	if l.od, err = granicaKvara(polje(1), false); err != nil {
		return l, fmt.Errorf("od %q: %w", polje(1), err)
	}
	if l.do, err = granicaKvara(polje(2), true); err != nil {
		return l, fmt.Errorf("do %q: %w", polje(2), err)
	}
	if l.do.Before(l.od) {
		return l, fmt.Errorf("razdoblje završava prije nego što počinje")
	}
	if l.do.After(sada) {
		return l, fmt.Errorf("razdoblje završava poslije današnjeg dana")
	}
	if l.danubehis != "" && !filepath.IsAbs(l.danubehis) {
		l.danubehis = filepath.Join(mapa, l.danubehis)
	}
	return l, nil
}

// citajProtokDanubeHIS čita satne protoke iz datoteke s DanubeHIS-a, po
// trenutku (unix, UTC). Prazan Q se preskače, a nečitljiv redak je greška.
func citajProtokDanubeHIS(staza string) (map[int64]float64, error) {
	sve, err := citajCSVDanubeHIS(staza)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", staza, err)
	}
	out := map[int64]float64{}
	for i, red := range sve[1:] {
		if len(red) < 3 || strings.TrimSpace(red[2]) == "" {
			continue
		}
		t, err1 := time.Parse("2006-01-02 15:04", strings.TrimSpace(red[1]))
		q, err2 := strconv.ParseFloat(strings.TrimSpace(red[2]), 64)
		if err1 != nil || err2 != nil {
			return nil, fmt.Errorf("%s, redak %d: nečitljivo vrijeme ili protok", staza, i+2)
		}
		out[t.Unix()] = q
	}
	return out, nil
}

// citajCSVDanubeHIS čita cijelu datoteku i provjerava zaglavlje.
func citajCSVDanubeHIS(staza string) ([][]string, error) {
	f, err := os.Open(staza)
	if err != nil {
		return nil, err
	}
	defer f.Close() //nolint:errcheck // datoteka se samo čita
	cr := csv.NewReader(f)
	cr.FieldsPerRecord = -1
	sve, err := cr.ReadAll()
	if err == nil && (len(sve) == 0 || len(sve[0]) < 3 || strings.TrimSpace(sve[0][1]) != "Time (UTC)" || sve[0][2] != "Q") {
		err = fmt.Errorf("zaglavlje nije \"Station code\",\"Time (UTC)\",Q")
	}
	return sve, err
}

// ispisiIspravkeProtoka piše po letvi broj sati, bez protoka, pa zbroj.
func ispisiIspravkeProtoka(w io.Writer, ishodi []ishodIspravka, upisi bool) {
	var b strings.Builder
	var z ishodIspravka
	for _, i := range ishodi {
		z.zamjena, z.brisanje, z.ostavljeno = z.zamjena+i.zamjena, z.brisanje+i.brisanje, z.ostavljeno+i.ostavljeno
		fmt.Fprintf(&b, "%-22s %s\n", i.letva, opisIspravka(i))
	}
	sati := models.UzBrojHR(z.zamjena+z.brisanje, "sat", "sata", "sati")
	if upisi {
		fmt.Fprintf(&b, "Ispravljeno je %d %s (%s).\n", z.zamjena+z.brisanje, sati, opisIspravka(z))
	} else {
		fmt.Fprintf(&b, "Ispravilo bi se %d %s (%s). Ništa nije promijenjeno; za ispravak pokreni isto uz -upisi.\n",
			z.zamjena+z.brisanje, sati, opisIspravka(z))
	}
	_, _ = io.WriteString(w, b.String()) // ispis u terminal; greška ispisa nema kamo
}

// opisIspravka: „zamjena 178, brisanje 3, ne dira se 0 (DanubeHIS ispod 1.000 m³/s)”.
func opisIspravka(i ishodIspravka) string {
	return fmt.Sprintf("zamjena %d, brisanje %d, ne dira se %d (DanubeHIS ispod 1.000 m³/s)", i.zamjena, i.brisanje, i.ostavljeno)
}
