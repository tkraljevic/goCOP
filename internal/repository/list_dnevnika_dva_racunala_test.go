package repository

import (
	"errors"
	"fmt"
	"math/rand/v2"
	"slices"
	"strings"
	"testing"
	"time"

	"gocop/internal/ledger"
	"gocop/internal/models"
)

// Isti list dnevnika mijenjaju dva računala prije razmjene: potvrde obiju
// strana i vodostaj upisan rukom ostaju, a svako računalo pokazuje isti list
// (apply_dnevnik_list.go).

// uObaSmjera je razmjena u kojoj oba računala dobiju sve što drugo ima
func uObaSmjera(t *testing.T, a, b *cvor) {
	t.Helper()
	razmijeni(t, a, b)
	razmijeni(t, b, a)
}

// programskiList je novi list s vodostajima koje je upisao program
func programskiList(t *testing.T, c *cvor, vodostaji string) *models.JournalSheet {
	t.Helper()
	l := &models.JournalSheet{JournalID: osnovaDnevnik, Date: danRedoslijeda, Staff: "RADNIK:2",
		WaterLevels: vodostaji, VodostajiPrograma: vodostaji}
	nuzno(t, NewJournalRepository(c.db, c.rec).SaveSheet(ctxRaz, l))
	return l
}

// promjenaLista je jedna radnja programa na listu; potvrđen list ne mijenja
type promjenaLista func(*models.JournalSheet)

var errPotvrdenProbni = errors.New("list je potvrđen")

func izmijeniProbni(c *cvor, id string, p promjenaLista) error {
	_, err := NewJournalRepository(c.db, c.rec).IzmijeniList(ctxRaz, id, func(l *models.JournalSheet) error {
		if l.IsConfirmed() {
			return errPotvrdenProbni
		}
		p(l)
		return nil
	})
	return err
}

func izmijeni(t *testing.T, c *cvor, id string, p promjenaLista) {
	t.Helper()
	nuzno(t, izmijeniProbni(c, id, p))
}

func potvrda(izvodjac bool, ime string) promjenaLista {
	kad := time.Now().UTC()
	return func(l *models.JournalSheet) {
		switch {
		case izvodjac && l.ContractorConfirmedAt == nil:
			l.ContractorConfirmedBy, l.ContractorConfirmedAt = ime, &kad
		case !izvodjac && l.SupervisorConfirmedAt == nil:
			l.SupervisorConfirmedBy, l.SupervisorConfirmedAt = ime, &kad
		}
	}
}

func osoblje(s string) promjenaLista { return func(l *models.JournalSheet) { l.Staff = s } }

// rucno su vodostaji upisani rukom; prazno ih briše
func rucno(tekst string) promjenaLista {
	return func(l *models.JournalSheet) { l.WaterLevels, l.VodostajiPrograma = tekst, "" }
}

// povuceno je „Povuci prilike”: ručne vodostaje program ne mijenja
func povuceno(tekst string) promjenaLista {
	return func(l *models.JournalSheet) {
		l.WeatherSource = "PROBA"
		if !l.RucniVodostaji() {
			l.WaterLevels, l.VodostajiPrograma = tekst, tekst
		}
	}
}

// opisLista je ono što se na listu gleda u ovim testovima
func opisLista(t *testing.T, c *cvor, id string) string {
	t.Helper()
	l, err := NewJournalRepository(c.db, c.rec).GetSheet(ctxRaz, id)
	nuzno(t, err)
	if l == nil {
		return "nema lista"
	}
	kad := func(v *time.Time) string {
		if v == nil {
			return "-"
		}
		return v.UTC().Format(time.RFC3339Nano)
	}
	return fmt.Sprintf("%s|%s|%s|%s %s|%s %s|%s", l.Staff, l.WaterLevels, l.VodostajiPrograma, l.ContractorConfirmedBy, kad(l.ContractorConfirmedAt),
		l.SupervisorConfirmedBy, kad(l.SupervisorConfirmedAt), l.UpdatedAt.UTC().Format(time.RFC3339Nano))
}

func TestListDnevnikaSDvaRacunala(t *testing.T) {
	const program = "Proba 240 cm"
	type korak struct {
		racunalo int // 0 ili 1; -1 je razmjena
		p        promjenaLista
	}
	razmjena := korak{racunalo: -1}
	for _, s := range []struct {
		opis               string
		koraci             []korak
		osoblje, vodostaji string
		izvodjac, nadzor   string
	}{
		{"izvođač na jednom, nadzor na drugom", []korak{{0, potvrda(true, "Iva Izvođač")}, {1, potvrda(false, "Nela Nadzor")}},
			"RADNIK:2", program, "Iva Izvođač", "Nela Nadzor"},
		{"potvrda i kasnija izmjena osoblja na drugom", []korak{{0, potvrda(true, "Iva Izvođač")}, {1, osoblje("RADNIK:5")}},
			"RADNIK:5", program, "Iva Izvođač", ""},
		{"potvrđen list i kasnija izmjena bez potvrde", []korak{{0, potvrda(true, "Iva Izvođač")}, {0, potvrda(false, "Nela Nadzor")}, {1, osoblje("RADNIK:9")}},
			"RADNIK:2", program, "Iva Izvođač", "Nela Nadzor"},
		{"potvrđen list i kasnija potvrda jedne strane", []korak{{0, potvrda(true, "Iva Izvođač")}, {0, potvrda(false, "Nela Nadzor")},
			{1, osoblje("RADNIK:9")}, {1, potvrda(false, "Drugi Nadzor")}},
			"RADNIK:2", program, "Iva Izvođač", "Nela Nadzor"},
		{"ista strana potvrdila na oba: ostaje prva", []korak{{0, potvrda(true, "Iva Izvođač")}, {1, potvrda(true, "Drugi Izvođač")}},
			"RADNIK:2", program, "Iva Izvođač", ""},
		{"ručni vodostaj i kasnije osoblje", []korak{{0, rucno("Proba 251 cm")}, {1, osoblje("RADNIK:3")}},
			"RADNIK:3", "Proba 251 cm", "", ""},
		{"ručni vodostaj i kasnije povučene prilike", []korak{{0, rucno("Proba 251 cm")}, {1, povuceno("Proba 244 cm")}},
			"RADNIK:2", "Proba 251 cm", "", ""},
		{"ručni vodostaj, povučene prilike pa osoblje", []korak{{0, rucno("Proba 251 cm")}, {1, povuceno("Proba 244 cm")}, {1, osoblje("RADNIK:3")}},
			"RADNIK:3", "Proba 251 cm", "", ""},
		{"ručni vodostaj i kasnija potvrda", []korak{{0, rucno("Proba 251 cm")}, {1, potvrda(false, "Nela Nadzor")}},
			"RADNIK:2", "Proba 251 cm", "", "Nela Nadzor"},
		{"stari ručni vodostaj ne vraća se", []korak{{0, rucno("Proba 251 cm")}, razmjena, {0, rucno("Proba 260 cm")}, {1, osoblje("RADNIK:3")}},
			"RADNIK:3", "Proba 260 cm", "", ""},
		{"drugi ručni vodostaj je kasniji", []korak{{0, rucno("Proba 251 cm")}, {1, rucno("Proba 253 cm")}},
			"RADNIK:2", "Proba 253 cm", "", ""},
		{"rukom upisan isti tekst kao programski", []korak{{0, rucno("Proba 251 cm")}, {1, rucno(program)}},
			"RADNIK:2", program, "", ""},
		{"isto računalo isprazni svoj ručni vodostaj", []korak{{0, rucno("Proba 251 cm")}, {0, rucno("")}, {1, osoblje("RADNIK:3")}},
			"RADNIK:3", "", "", ""},
		{"drugo računalo isprazni primljeni ručni vodostaj", []korak{{0, rucno("")}, {0, rucno("Proba 251 cm")}, razmjena, {1, rucno("")}},
			"RADNIK:2", "", "", ""},
		{"drugo računalo vrati raniji ručni vodostaj", []korak{{0, rucno("Proba 251 cm")}, {0, rucno("Proba 260 cm")}, razmjena, {1, rucno("Proba 251 cm")}},
			"RADNIK:2", "Proba 251 cm", "", ""},
		{"poslije pražnjenja program opet upiše isto", []korak{{0, rucno("")}, razmjena, {1, povuceno(program)}},
			"RADNIK:2", program, "", ""},
	} {
		t.Run(s.opis, func(t *testing.T) {
			sNedovrsenima(t)
			a, b := noviCvor(t, "ured"), noviCvor(t, "teren")
			racunala := []*cvor{a, b}
			l := programskiList(t, a, program)
			uObaSmjera(t, a, b)
			for _, k := range s.koraci {
				if k.racunalo < 0 {
					uObaSmjera(t, a, b)
					continue
				}
				izmijeni(t, racunala[k.racunalo], l.ID, k.p)
			}
			poslijeRazmjene := func(kad string) {
				t.Helper()
				for _, c := range racunala {
					got, err := NewJournalRepository(c.db, c.rec).GetSheet(ctxRaz, l.ID)
					nuzno(t, err)
					if got.Staff != s.osoblje || got.WaterLevels != s.vodostaji || got.ContractorConfirmedBy != s.izvodjac || got.SupervisorConfirmedBy != s.nadzor {
						t.Errorf("%s, %s: osoblje %q, vodostaji %q, izvođač %q, nadzor %q; očekivano %q, %q, %q, %q", kad, c.ime,
							got.Staff, got.WaterLevels, got.ContractorConfirmedBy, got.SupervisorConfirmedBy, s.osoblje, s.vodostaji, s.izvodjac, s.nadzor)
					}
				}
				if x, y := opisLista(t, a, l.ID), opisLista(t, b, l.ID); x != y {
					t.Errorf("%s: računala pokazuju različit list:\n%s\n%s", kad, x, y)
				}
			}
			uObaSmjera(t, a, b)
			poslijeRazmjene("nakon razmjene")
			ukupno := brojVerzijaLista(t, a, l.ID)
			for _, c := range racunala {
				_, err := ponovnoPokretanje(t, c)
				nuzno(t, err)
			}
			poslijeRazmjene("nakon ponovnog pokretanja")
			for _, c := range racunala {
				_, err := SazmiKnjigu(ctxRaz, c.db, c.rec, time.Now().Add(time.Hour))
				nuzno(t, err)
				_, err = ponovnoPokretanje(t, c)
				nuzno(t, err)
			}
			poslijeRazmjene("nakon sažimanja")
			if n := brojVerzijaLista(t, a, l.ID); n != ukupno {
				t.Errorf("primjena, obnova i sažimanje mijenjaju broj verzija lista: %d, prije %d", n, ukupno)
			}
		})
	}
}

// brojVerzijaLista je broj verzija lista u knjizi računala
func brojVerzijaLista(t *testing.T, c *cvor, id string) int {
	t.Helper()
	return verzijaZapisa(t, c.db, EntityJournalSheets, id)
}

// Lokalno spremanje i složeni list uvijek kažu isto, a isti skup verzija daje
// isti list na svakom računalu, kojim god redom stigao i nakon ponovnog
// pokretanja
func TestListDnevnikaNasumicanRedoslijed(t *testing.T) {
	predlozak := noviCvor(t, "predložak")
	for sjeme := uint64(1); sjeme <= 12; sjeme++ {
		t.Run(fmt.Sprintf("sjeme %d", sjeme), func(t *testing.T) {
			sNedovrsenima(t)
			r := rand.New(rand.NewPCG(sjeme, 106))
			racunala := []*cvor{kopijaCvora(t, predlozak, "ured"), kopijaCvora(t, predlozak, "teren"), kopijaCvora(t, predlozak, "centar")}
			l := programskiList(t, racunala[0], "Proba 240 cm")
			uObaSmjera(t, racunala[0], racunala[1])
			uObaSmjera(t, racunala[1], racunala[2])
			for range 14 {
				c := racunala[r.IntN(3)]
				if r.IntN(4) == 0 {
					uObaSmjera(t, c, racunala[r.IntN(3)])
					continue
				}
				nasumicnaRadnja(t, r, c, l.ID)
			}
			for range 2 {
				uObaSmjera(t, racunala[0], racunala[1])
				uObaSmjera(t, racunala[1], racunala[2])
				uObaSmjera(t, racunala[2], racunala[0])
			}
			sve, err := racunala[0].rec.History(ctxRaz, EntityJournalSheets, l.ID)
			nuzno(t, err)
			ocekuje := opisLista(t, racunala[0], l.ID)
			for i := range 3 {
				c := kopijaCvora(t, predlozak, fmt.Sprintf("novo %d", i))
				r.Shuffle(len(sve), func(i, j int) { sve[i], sve[j] = sve[j], sve[i] })
				for p := range slices.Chunk(slices.Clone(sve), 1+r.IntN(3)) {
					nuzno(t, primiPaket(t, c, p...))
				}
				racunala = append(racunala, c)
			}
			for _, c := range racunala {
				if got := opisLista(t, c, l.ID); got != ocekuje {
					t.Errorf("%s:\n%s\nočekivano:\n%s", c.ime, got, ocekuje)
				}
				_, err := ponovnoPokretanje(t, c)
				nuzno(t, err)
				if got := opisLista(t, c, l.ID); got != ocekuje {
					t.Errorf("%s nakon ponovnog pokretanja:\n%s\nočekivano:\n%s", c.ime, got, ocekuje)
				}
				if n := brojVerzijaLista(t, c, l.ID); n != len(sve) {
					t.Errorf("%s: %d verzija lista, a treba %d", c.ime, n, len(sve))
				}
			}
		})
	}
}

// nasumicnaRadnja promijeni list na računalu c; što je osoba spremila, to na
// tom računalu i piše, i nakon ponovnog pokretanja
func nasumicnaRadnja(t *testing.T, r *rand.Rand, c *cvor, id string) {
	t.Helper()
	broj := fmt.Sprintf("Proba %d cm", 250+r.IntN(4))
	radnje := []promjenaLista{osoblje(fmt.Sprintf("RADNIK:%d", 1+r.IntN(9))), rucno(broj), rucno(""), povuceno(fmt.Sprintf("Proba %d cm", 240+r.IntN(3))),
		osoblje("RADNIK:2"), rucno(broj), potvrda(r.IntN(2) == 0, "Osoba s računala "+c.ime)}
	err := izmijeniProbni(c, id, radnje[r.IntN(len(radnje))])
	if errors.Is(err, errPotvrdenProbni) {
		return
	}
	nuzno(t, err)
	spremljeno := opisLista(t, c, id)
	_, err = ponovnoPokretanje(t, c)
	nuzno(t, err)
	if got := opisLista(t, c, id); got != spremljeno {
		t.Errorf("%s: spremljeno\n%s\na nakon ponovnog pokretanja\n%s", c.ime, spremljeno, got)
	}
}

// Računalo na starijem izdanju površinu vodi po zadnjoj verziji i ne piše
// polje s tekstom programa; ništa od toga ne ruši primjenu, a nečitljiva
// starija verzija ne sprječava list
func TestListDnevnikaSaStarijegIzdanja(t *testing.T) {
	sNedovrsenima(t)
	c := noviCvor(t, "ured")
	l := models.JournalSheet{ID: vid(900), JournalID: osnovaDnevnik, Number: 1, Date: danRedoslijeda, WaterLevels: "Proba 240 cm"}
	stara := verzijaZa(t, EntityJournalSheets, l.ID, vid(1), l)
	stara.Payload = []byte(strings.Replace(string(stara.Payload), `"number":1`, `"number":"jedan"`, 1))
	kad := danRedoslijeda
	l.ContractorConfirmedBy, l.ContractorConfirmedAt = "Iva Izvođač", &kad
	potvrdena := verzijaZa(t, EntityJournalSheets, l.ID, vid(2), l)
	l.ContractorConfirmedBy, l.ContractorConfirmedAt, l.Staff = "", nil, "RADNIK:4"
	zadnja := verzijaZa(t, EntityJournalSheets, l.ID, vid(3), l)
	for _, v := range []ledger.Version{zadnja, stara, potvrdena} {
		nuzno(t, primiPaket(t, c, v))
	}
	got, err := NewJournalRepository(c.db, c.rec).GetSheet(ctxRaz, l.ID)
	nuzno(t, err)
	if got.Staff != "RADNIK:4" || got.ContractorConfirmedBy != "Iva Izvođač" || got.WaterLevels != "Proba 240 cm" {
		t.Errorf("na površini %+v", got)
	}
	kriva := stara
	kriva.EntityID, kriva.VersionID = vid(901), vid(4)
	if err := primiPaket(t, c, kriva); err == nil {
		t.Error("nečitljiva zadnja verzija prošla je bez greške")
	}
}
