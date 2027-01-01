package repository

import (
	"encoding/json"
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
		{"ručni vodostaj, a na drugom potvrde obje strane", []korak{{0, rucno("Proba 251 cm")}, {1, potvrda(true, "Iva Izvođač")}, {1, potvrda(false, "Nela Nadzor")}},
			"RADNIK:2", "Proba 251 cm", "Iva Izvođač", "Nela Nadzor"},
		{"ručni vodostaj na oba, a na drugom i obje potvrde", []korak{{0, rucno("Proba 251 cm")}, {1, rucno("Proba 253 cm")},
			{1, potvrda(true, "Iva Izvođač")}, {1, potvrda(false, "Nela Nadzor")}},
			"RADNIK:2", "Proba 253 cm", "Iva Izvođač", "Nela Nadzor"},
		{"izvođač na jednom, a obje strane na drugom: vrijede potvrde s potvrđenog lista", []korak{{0, potvrda(true, "Drugi Izvođač")},
			{1, potvrda(true, "Iva Izvođač")}, {1, potvrda(false, "Nela Nadzor")}},
			"RADNIK:2", program, "Iva Izvođač", "Nela Nadzor"},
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
			if n := brojVerzijaLista(t, a, l.ID); n != ukupno {
				t.Errorf("obnova površine mijenja broj verzija lista: %d, prije %d", n, ukupno)
			}
			for _, c := range racunala {
				_, err := SazmiKnjigu(ctxRaz, c.db, c.rec, time.Now().Add(time.Hour))
				nuzno(t, err)
				_, err = ponovnoPokretanje(t, c)
				nuzno(t, err)
			}
			poslijeRazmjene("nakon sažimanja")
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
	for sjeme := uint64(1); sjeme <= 15; sjeme++ {
		t.Run(fmt.Sprintf("sjeme %d", sjeme), func(t *testing.T) {
			sNedovrsenima(t)
			r := rand.New(rand.NewPCG(sjeme, 106))
			racunala := []*cvor{kopijaCvora(t, predlozak, "ured"), kopijaCvora(t, predlozak, "teren"), kopijaCvora(t, predlozak, "centar")}
			l := programskiList(t, racunala[0], "Proba 240 cm")
			uObaSmjera(t, racunala[0], racunala[1])
			uObaSmjera(t, racunala[1], racunala[2])
			starije := sjeme%3 == 0 // teren je na starijem izdanju, do kraja razmjene
			for range 14 {
				c := racunala[r.IntN(3)]
				if r.IntN(4) == 0 {
					uObaSmjera(t, c, racunala[r.IntN(3)])
					continue
				}
				nasumicnaRadnja(t, r, c, l.ID, starije && c == racunala[1])
			}
			for range 2 {
				uObaSmjera(t, racunala[0], racunala[1])
				uObaSmjera(t, racunala[1], racunala[2])
				uObaSmjera(t, racunala[2], racunala[0])
			}
			if starije { // nakon nadogradnje površinu ispravi obnova pri pokretanju
				_, err := ponovnoPokretanje(t, racunala[1])
				nuzno(t, err)
			}
			sve, err := racunala[0].rec.History(ctxRaz, EntityJournalSheets, l.ID)
			nuzno(t, err)
			ocekuje := opisLista(t, racunala[0], l.ID)
			potvrdeNisuNestale(t, racunala[0], l.ID, sve)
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

// potvrdeNisuNestale: strana koja je list potvrdila u bilo kojoj verziji
// stoji na listu
func potvrdeNisuNestale(t *testing.T, c *cvor, id string, sve []ledger.Version) {
	t.Helper()
	got, err := NewJournalRepository(c.db, c.rec).GetSheet(ctxRaz, id)
	nuzno(t, err)
	for _, v := range sve {
		var l models.JournalSheet
		nuzno(t, json.Unmarshal(v.Payload, &l))
		if l.ContractorConfirmedAt != nil && got.ContractorConfirmedAt == nil || l.SupervisorConfirmedAt != nil && got.SupervisorConfirmedAt == nil {
			t.Errorf("potvrda iz verzije %s nestala je s lista", v.VersionID)
		}
	}
}

// nasumicnaRadnja promijeni list na računalu c; što je osoba spremila, to na
// tom računalu i piše, i nakon ponovnog pokretanja. Računalo na starijem
// izdanju mijenja zadnju verziju iz knjige i ništa drugo ne bilježi.
func nasumicnaRadnja(t *testing.T, r *rand.Rand, c *cvor, id string, starije bool) {
	t.Helper()
	broj := fmt.Sprintf("Proba %d cm", 250+r.IntN(4))
	radnje := []promjenaLista{osoblje(fmt.Sprintf("RADNIK:%d", 1+r.IntN(9))), rucno(broj), rucno(""), povuceno(fmt.Sprintf("Proba %d cm", 240+r.IntN(3))),
		osoblje("RADNIK:2"), rucno(broj), potvrda(r.IntN(2) == 0, "Osoba s računala "+c.ime)}
	radnja := radnje[r.IntN(len(radnje))]
	if starije {
		starijeIzdanjeMijenja(t, c, id, radnja)
		return
	}
	var upisano string
	err := izmijeniProbni(c, id, func(l *models.JournalSheet) {
		radnja(l)
		upisano = l.Staff + "|" + l.WaterLevels + "|" + l.VodostajiPrograma + "|" + l.ContractorConfirmedBy + " "
	})
	if errors.Is(err, errPotvrdenProbni) {
		return
	}
	nuzno(t, err)
	spremljeno := opisLista(t, c, id)
	if !strings.HasPrefix(spremljeno, upisano) {
		t.Errorf("%s: osoba je spremila\n%s\na na listu piše\n%s", c.ime, upisano, spremljeno)
	}
	_, err = ponovnoPokretanje(t, c)
	nuzno(t, err)
	if got := opisLista(t, c, id); got != spremljeno {
		t.Errorf("%s: spremljeno\n%s\na nakon ponovnog pokretanja\n%s", c.ime, spremljeno, got)
	}
}

// starijeIzdanjeMijenja upisuje u knjigu ono što bi upisao stariji program:
// zadnju verziju s promjenom
func starijeIzdanjeMijenja(t *testing.T, c *cvor, id string, p promjenaLista) {
	t.Helper()
	zadnja, err := c.rec.Latest(ctxRaz, EntityJournalSheets, id)
	nuzno(t, err)
	var l models.JournalSheet
	nuzno(t, json.Unmarshal(zadnja.Payload, &l))
	if l.IsConfirmed() {
		return
	}
	p(&l)
	l.UpdatedAt = time.Now().UTC()
	tx, err := c.db.BeginTx(ctxRaz, nil)
	nuzno(t, err)
	defer tx.Rollback()
	_, err = c.rec.RecordIn(ctxRaz, tx, zadnja.Channel, EntityJournalSheets, id, l)
	nuzno(t, err)
	nuzno(t, tx.Commit())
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

// Kad se dio spremanja ili primjene lista ne da napraviti, greška izađe i
// ništa se ne sprema
func TestListDnevnikaGreskeBaze(t *testing.T) {
	stani := func(kad string) string {
		return `CREATE TRIGGER proba_stani BEFORE ` + kad + ` BEGIN SELECT RAISE(ABORT, 'proba'); END`
	}
	for _, s := range []struct{ opis, kvar string }{
		{"knjiga se ne čita", `ALTER TABLE record_versions RENAME TO record_versions_proba`},
		{"knjiga se ne piše", stani(`INSERT ON record_versions`)},
		{"površina se ne piše", stani(`UPDATE ON journal_sheets`)},
	} {
		t.Run(s.opis, func(t *testing.T) {
			c := noviCvor(t, "ured")
			l := programskiList(t, c, "Proba 240 cm")
			prije := opisLista(t, c, l.ID)
			_, err := c.db.Exec(s.kvar)
			nuzno(t, err)
			if izmijeniProbni(c, l.ID, rucno("Proba 251 cm")) == nil {
				t.Error("spremanje lista prošlo je bez greške")
			}
			if NewJournalRepository(c.db, c.rec).SaveSheet(ctxRaz, l) == nil {
				t.Error("spremanje cijelog lista prošlo je bez greške")
			}
			if got := opisLista(t, c, l.ID); got != prije {
				t.Errorf("list je promijenjen: %s, prije %s", got, prije)
			}
		})
	}
	t.Run("primjena bez knjige", func(t *testing.T) {
		c := noviCvor(t, "ured")
		l := programskiList(t, c, "Proba 240 cm")
		v, err := c.rec.Latest(ctxRaz, EntityJournalSheets, l.ID)
		nuzno(t, err)
		_, err = c.db.Exec(`ALTER TABLE record_versions RENAME TO record_versions_proba`)
		nuzno(t, err)
		if _, ide, err := slozenoDijeteZaPovrsinu(ctxRaz, c.rec, *v); err == nil || ide {
			t.Errorf("izbor verzije bez knjige: ide %v, greška %v", ide, err)
		}
		tx, err := c.db.BeginTx(ctxRaz, nil)
		nuzno(t, err)
		defer tx.Rollback()
		if primijeniListDnevnika(ctxRaz, tx, *v) == nil {
			t.Error("primjena bez knjige prošla je bez greške")
		}
	})
}

// Dnevnik obrisan s listom ostaje obrisan i kad potvrda lista s drugog
// računala stigne poslije brisanja
func TestListDnevnikaObrisanOstajeObrisan(t *testing.T) {
	sNedovrsenima(t)
	a, b := noviCvor(t, "ured"), noviCvor(t, "teren")
	repo := NewJournalRepository(a.db, a.rec)
	j := &models.Journal{AreaID: 16, Kind: models.JournalKindDefense, Title: "Probni dnevnik", Year: 2026}
	nuzno(t, repo.SaveJournal(ctxRaz, j))
	l := &models.JournalSheet{JournalID: j.ID, Date: danRedoslijeda}
	nuzno(t, repo.SaveSheet(ctxRaz, l))
	uObaSmjera(t, a, b)
	izmijeni(t, b, l.ID, potvrda(true, "Iva Izvođač"))
	_, err := repo.ArhivirajDnevnik(ctxRaz, j)
	nuzno(t, err)
	uObaSmjera(t, b, a)
	for _, c := range []*cvor{a, b} {
		if got := opisLista(t, c, l.ID); got != "nema lista" {
			t.Errorf("%s: %s", c.ime, got)
		}
		_, err := ponovnoPokretanje(t, c)
		nuzno(t, err)
		if got := opisLista(t, c, l.ID); got != "nema lista" {
			t.Errorf("%s nakon ponovnog pokretanja: %s", c.ime, got)
		}
	}
}

// List potvrđen potvrdama s dva računala ostaje kakav je i kad treće, koje za
// potvrdu izvođača ne zna, upiše verziju s obje potvrde
func TestListDnevnikaPotvrdenNeMijenjaTreceRacunalo(t *testing.T) {
	sNedovrsenima(t)
	a, b, c := noviCvor(t, "ured"), noviCvor(t, "teren"), noviCvor(t, "stariji program")
	l := programskiList(t, a, "Proba 240 cm")
	uObaSmjera(t, a, b)
	uObaSmjera(t, a, c)
	izmijeni(t, a, l.ID, rucno("Proba 251 cm"))
	izmijeni(t, a, l.ID, potvrda(true, "Iva Izvođač"))
	izmijeni(t, b, l.ID, potvrda(false, "Nela Nadzor"))
	uObaSmjera(t, a, b)
	uObaSmjera(t, b, c)
	potvrdeno := opisLista(t, a, l.ID)
	if !strings.HasPrefix(potvrdeno, "RADNIK:2|Proba 251 cm||Iva Izvođač ") {
		t.Fatalf("list prije treće potvrde: %s", potvrdeno)
	}

	// stariji program pokazuje zadnju verziju, na kojoj izvođača nema
	starijeIzdanjeMijenja(t, c, l.ID, potvrda(true, "Drugi Izvođač"))
	uObaSmjera(t, c, a)
	uObaSmjera(t, a, b)
	for _, x := range []*cvor{a, b} {
		if got := opisLista(t, x, l.ID); got != potvrdeno {
			t.Errorf("%s: potvrđen list je promijenjen:\n%s\nprije:\n%s", x.ime, got, potvrdeno)
		}
	}
}

// sviRedoslijedi su svi redoslijedi brojeva od 0 do n-1
func sviRedoslijedi(n int) [][]int {
	out := [][]int{{}}
	for i := range n {
		var dalje [][]int
		for _, r := range out {
			for mjesto := range len(r) + 1 {
				dalje = append(dalje, slices.Insert(slices.Clone(r), mjesto, i))
			}
		}
		out = dalje
	}
	return out
}

// Iste verzije lista daju isti list kojim god redom stigle, a tako ostaje i
// poslije ponovnog pokretanja i sažimanja povijesti
func TestListDnevnikaSviRedoslijedi(t *testing.T) {
	const program, rucni = "Proba 240 cm", "Proba 251 cm"
	kad := func(sat int) *time.Time { v := danRedoslijeda.Add(time.Duration(sat) * time.Hour); return &v }
	list := func(osoblje, voda string, izvodjac string, izvodjacKad *time.Time, nadzor string, nadzorKad *time.Time) models.JournalSheet {
		l := models.JournalSheet{JournalID: osnovaDnevnik, Number: 1, Date: danRedoslijeda, Staff: osoblje, WaterLevels: voda,
			ContractorConfirmedBy: izvodjac, ContractorConfirmedAt: izvodjacKad, SupervisorConfirmedBy: nadzor, SupervisorConfirmedAt: nadzorKad}
		if voda == program {
			l.VodostajiPrograma = program
		}
		return l
	}
	type upisana struct {
		cvor string
		list models.JournalSheet
	}
	sNedovrsenima(t)
	c := noviCvor(t, "novo")
	ocekivano := map[string][2]string{} // po oznaci lista: što se provjerava i što na listu treba pisati
	provjeri := func(kada string) {
		t.Helper()
		for id, x := range ocekivano {
			if got := opisLista(t, c, id); !strings.HasPrefix(got, x[1]) {
				t.Errorf("%s, %s: list %s ima %s, očekivano %s", x[0], kada, id, got, x[1])
			}
		}
	}
	for i, s := range []struct {
		opis    string
		verzije []upisana
		ocekuje string
	}{
		{"potvrde s dva računala, pa obje s trećeg", []upisana{
			{"ured", list("RADNIK:2", program, "", nil, "", nil)},
			{"ured", list("RADNIK:2", rucni, "Iva Izvođač", kad(2), "", nil)},
			{"teren", list("RADNIK:2", program, "", nil, "Nela Nadzor", kad(3))},
			{"centar", list("RADNIK:7", program, "Drugi Izvođač", kad(4), "Nela Nadzor", kad(3))},
			{"ured", list("RADNIK:9", rucni, "Iva Izvođač", kad(2), "", nil)},
		}, "RADNIK:2|Proba 251 cm||Iva Izvođač 2026-09-20T02:00:00Z|Nela Nadzor 2026-09-20T03:00:00Z|"},
		{"obje potvrde s jednog, ručni vodostaj s drugog", []upisana{
			{"ured", list("RADNIK:2", program, "", nil, "", nil)},
			{"ured", list("RADNIK:2", rucni, "", nil, "", nil)},
			{"teren", list("RADNIK:3", program, "Iva Izvođač", kad(3), "", nil)},
			{"teren", list("RADNIK:3", program, "Iva Izvođač", kad(3), "Nela Nadzor", kad(4))},
			{"ured", list("RADNIK:9", rucni, "", nil, "", nil)},
		}, "RADNIK:3|Proba 251 cm||Iva Izvođač 2026-09-20T03:00:00Z|Nela Nadzor 2026-09-20T04:00:00Z|"},
	} {
		for j, red := range sviRedoslijedi(len(s.verzije)) {
			broj := 10000*(i+1) + 10*j
			id := vid(broj + 9)
			for _, n := range red {
				v := s.verzije[n]
				v.list.ID, v.list.UpdatedAt = id, *kad(10 + n)
				x := verzijaZa(t, EntityJournalSheets, id, vid(broj+n), v.list)
				x.NodeID = v.cvor
				nuzno(t, primiPaket(t, c, x))
			}
			ocekivano[id] = [2]string{s.opis, s.ocekuje}
		}
	}
	provjeri("poslije primanja")
	_, err := ponovnoPokretanje(t, c)
	nuzno(t, err)
	provjeri("poslije ponovnog pokretanja")
	_, err = SazmiKnjigu(ctxRaz, c.db, c.rec, time.Now().Add(time.Hour))
	nuzno(t, err)
	_, err = ponovnoPokretanje(t, c)
	nuzno(t, err)
	provjeri("poslije sažimanja")
}
