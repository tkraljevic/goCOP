package main

// Jednokratno uklanjanje starih kvarova mjernog uređaja iz očitanja (Odluke
// (5. 12. 2026.)): gocop -ukloni-kvarove <datoteka> [-upisi].
//
// Uklanja sva preuzeta očitanja s vodostajem izvan općeg raspona i preuzeta
// očitanja u razdobljima kvara iz datoteke. Bez -upisi samo ispiše što bi
// uklonio, po letvi i razdoblju; s -upisi briše očitanja verzijom u knjizi i
// za svako ostavlja trag u odbačenima, koji putuje razmjenom. Pokreće se dok
// program ne radi, na jednom računalu; ostala brisanje dobiju razmjenom.
//
// Datoteka je CSV s točkom sa zarezom i zaglavljem:
//
//	letva;od;do;najmanje;najvise;napomena
//
// letva je šifra iz registra; od i do su datum (GGGG-MM-DD) ili datum sa
// satom (GGGG-MM-DD SS:MM) po našem vremenu, a do bez sata uključuje cijeli
// dan; najmanje i najvise su uključive granice vodostaja u cm i smiju biti
// prazne. Letva, od i do moraju biti zadani: prazno ne znači „sve”. Popis
// stvarnih kvarova ne stoji u repozitoriju.

import (
	"context"
	"encoding/csv"
	"fmt"
	"io"
	"net"
	"os"
	"slices"
	"strconv"
	"strings"
	"time"

	"gocop/internal/models"
	"gocop/internal/repository"
	"gocop/internal/svjeza"
)

// stupciKvarova je zaglavlje datoteke s razdobljima kvara.
var stupciKvarova = []string{"letva", "od", "do", "najmanje", "najvise", "napomena"}

// ukloniKvarove čita datoteku, pita repozitorij što bi uklonio (ili to
// uklanja) i ispisuje zbroj.
func ukloniKvarove(ctx context.Context, repo *repository.ReadingRepository, datoteka string, upisi bool, w io.Writer, sada time.Time) error {
	f, err := os.Open(datoteka)
	if err != nil {
		return err
	}
	defer f.Close() //nolint:errcheck // datoteka se samo čita
	pravila, err := citajPravilaKvara(f)
	if err != nil {
		return fmt.Errorf("%s: %w", datoteka, err)
	}
	skupine, err := repo.UkloniKvarove(ctx, pravila, podrijetlaPreuzetih(), sada, upisi)
	if err != nil {
		return err
	}
	ispisiKvarove(w, skupine, upisi)
	return nil
}

// podrijetlaPreuzetih su podrijetla očitanja koja program preuzima sam:
// javne stranice, telemetrija i strani izvori uživo.
func podrijetlaPreuzetih() []string {
	out := make([]string, 0, len(svjeza.IzvoriUzivo))
	for p := range svjeza.IzvoriUzivo {
		out = append(out, p)
	}
	slices.Sort(out)
	return out
}

// citajPravilaKvara čita datoteku s razdobljima kvara. Redak bez letve ili
// bez razdoblja je greška, ne „sve”.
func citajPravilaKvara(r io.Reader) ([]repository.PraviloKvara, error) {
	cr := csv.NewReader(r)
	cr.Comma = ';'
	cr.FieldsPerRecord = -1
	sve, err := cr.ReadAll()
	if err != nil {
		return nil, err
	}
	if len(sve) == 0 {
		return nil, fmt.Errorf("datoteka je prazna; prvi redak je zaglavlje %s", strings.Join(stupciKvarova, ";"))
	}
	if glava := strings.TrimPrefix(strings.Join(sve[0], ";"), "\ufeff"); !strings.HasPrefix(glava, strings.Join(stupciKvarova[:5], ";")) {
		return nil, fmt.Errorf("prvi redak mora biti zaglavlje %s", strings.Join(stupciKvarova, ";"))
	}
	var out []repository.PraviloKvara
	for i, red := range sve[1:] {
		if strings.TrimSpace(strings.Join(red, "")) == "" {
			continue
		}
		p, err := praviloKvara(red)
		if err != nil {
			return nil, fmt.Errorf("redak %d: %w", i+2, err)
		}
		out = append(out, p)
	}
	return out, nil
}

// praviloKvara čita jedan redak.
func praviloKvara(red []string) (repository.PraviloKvara, error) {
	polje := func(i int) string {
		if i < len(red) {
			return strings.TrimSpace(red[i])
		}
		return ""
	}
	p := repository.PraviloKvara{Letva: polje(0), Napomena: polje(5)}
	if p.Letva == "" {
		return p, fmt.Errorf("nema šifre letve")
	}
	var err error
	if p.Od, err = granicaKvara(polje(1), false); err != nil {
		return p, fmt.Errorf("od %q: %w", polje(1), err)
	}
	if p.Do, err = granicaKvara(polje(2), true); err != nil {
		return p, fmt.Errorf("do %q: %w", polje(2), err)
	}
	if p.Najmanje, err = cmIliNista(polje(3)); err != nil {
		return p, fmt.Errorf("najmanje %q: %w", polje(3), err)
	}
	if p.Najvise, err = cmIliNista(polje(4)); err != nil {
		return p, fmt.Errorf("najvise %q: %w", polje(4), err)
	}
	return p, nil
}

// granicaKvara čita početak ili kraj razdoblja po našem vremenu; kraj bez
// sata vrijedi do kraja dana. Prazno je greška.
func granicaKvara(s string, kraj bool) (time.Time, error) {
	if s == "" {
		return time.Time{}, fmt.Errorf("razdoblje treba i početak i kraj")
	}
	if t, err := time.ParseInLocation("2006-01-02 15:04", s, models.Zagreb); err == nil {
		return t, nil
	}
	t, err := time.ParseInLocation("2006-01-02", s, models.Zagreb)
	if err != nil {
		return time.Time{}, fmt.Errorf("treba GGGG-MM-DD ili GGGG-MM-DD SS:MM")
	}
	if kraj {
		t = t.AddDate(0, 0, 1).Add(-time.Second)
	}
	return t, nil
}

func cmIliNista(s string) (*int, error) {
	if s == "" {
		return nil, nil
	}
	v, err := strconv.Atoi(strings.Replace(s, "−", "-", 1))
	if err != nil {
		return nil, fmt.Errorf("treba cijeli broj cm")
	}
	return &v, nil
}

// ispisiKvarove piše po letvi i razdoblju koliko očitanja odlazi, od kada do
// kada i u kojem rasponu vrijednosti, pa zbroj.
func ispisiKvarove(w io.Writer, skupine []SkupinaZaIspis, upisi bool) {
	ispis := ""
	var zbroj repository.SkupinaKvara
	for _, s := range skupine {
		zbroj.Broj += s.Broj
		zbroj.Ispraznjeno += s.Ispraznjeno
		zbroj.Tragova += s.Tragova
		ispis += fmt.Sprintf("%-22s %-44s %s\n", s.Letva, opisPravila(s.Pravilo), opisSkupine(s))
	}
	_, _ = io.WriteString(w, ispis+zbrojKvarova(zbroj, upisi)) // ispis u terminal; greška ispisa nema kamo
}

// zbrojKvarova je zadnji redak ispisa: koliko je uklonjeno i upisano, ili
// koliko bi se uklonilo.
func zbrojKvarova(z repository.SkupinaKvara, upisi bool) string {
	ocitanja := models.UzBrojHR(z.Broj, "očitanje", "očitanja", "očitanja")
	if upisi {
		return fmt.Sprintf("Uklonjeno je %d %s (%s), upisano %d %s u odbačena očitanja.\n", z.Broj, ocitanja, obrisanoIspraznjeno(z),
			z.Tragova, models.UzBrojHR(z.Tragova, "trag", "traga", "tragova"))
	}
	return fmt.Sprintf("Uklonilo bi se %d %s (%s). Ništa nije promijenjeno; za uklanjanje pokreni isto uz -upisi.\n", z.Broj, ocitanja, obrisanoIspraznjeno(z))
}

// obrisanoIspraznjeno: „obrisano 790, ispražnjen vodostaj 6”. Ispražnjeno
// očitanje ostaje u bazi s kišom, temperaturom ili izmjerenim protokom.
func obrisanoIspraznjeno(s repository.SkupinaKvara) string {
	return fmt.Sprintf("obrisano %d, ispražnjen vodostaj %d", s.Broj-s.Ispraznjeno, s.Ispraznjeno)
}

// SkupinaZaIspis je skupina kakvu vraća repozitorij.
type SkupinaZaIspis = repository.SkupinaKvara

// opisPravila: „izvan općeg raspona” ili razdoblje s granicama.
func opisPravila(p *repository.PraviloKvara) string {
	if p == nil {
		return "izvan općeg raspona"
	}
	s := satKvara(p.Od) + " – " + satKvara(p.Do)
	if p.Najmanje != nil {
		s += fmt.Sprintf(", od %d cm", *p.Najmanje)
	}
	if p.Najvise != nil {
		s += fmt.Sprintf(", do %d cm", *p.Najvise)
	}
	return s
}

// opisSkupine: „796 očitanja, 21. 9. 2026. 20 h – 24. 10. 2026. 23 h, od 19
// do 207 cm” ili „nijedno očitanje”.
func opisSkupine(s repository.SkupinaKvara) string {
	if s.Broj == 0 {
		return "nijedno očitanje"
	}
	return fmt.Sprintf("%d %s (%s), %s – %s, od %d do %d cm", s.Broj, models.UzBrojHR(s.Broj, "očitanje", "očitanja", "očitanja"),
		obrisanoIspraznjeno(s), satKvara(s.Od), satKvara(s.Do), s.Najmanji, s.Najveci)
}

func satKvara(t time.Time) string { return t.In(models.Zagreb).Format("2. 1. 2006. 15:04") }

// programRadi javlja odgovara li web sučelje ovog računala: naredba ne smije
// raditi uz program, jer bi oba pisala u istu bazu i knjigu.
func programRadi(addr string, razmjena int) bool {
	for _, p := range portoviPrograma(addr, razmjena) {
		if c, err := net.DialTimeout("tcp", net.JoinHostPort("127.0.0.1", p), 300*time.Millisecond); err == nil {
			_ = c.Close() // veza je služila samo za provjeru
			return true
		}
	}
	return false
}

// portoviPrograma su portovi na kojima program sluša dok radi: port
// razmjene (kad je uključena) i port web sučelja; uz port 80 i 8080, na koji
// program sam prijeđe kad je 80 zauzet. Port razmjene ne ovisi o adresi s
// kojom je program pokrenut.
func portoviPrograma(addr string, razmjena int) []string {
	var out []string
	if razmjena > 0 {
		out = append(out, strconv.Itoa(razmjena))
	}
	_, port, err := net.SplitHostPort(addr)
	if err != nil || port == "" {
		return out
	}
	if port == "80" {
		return append(out, port, "8080")
	}
	return append(out, port)
}
