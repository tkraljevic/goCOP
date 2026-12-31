package ulaganje

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"log"
	"os"
	"sort"
	"strings"
	"time"

	"github.com/google/uuid"
	"gocop/internal/arhiva"
	gocopdb "gocop/internal/db"
	"gocop/internal/models"
	"gocop/internal/repository"
)

// razvrstaj dijeli očitanja po tome smiju li i kako u arhivu. Sumnjivo se ne
// ulaže: arhiva nema mjesto za sumnju po vrijednosti, pa bi ondje izgledalo
// kao mjerenje. Ručno čija kvaliteta nije na popisu pouzdanih ne ulaže se
// cijelo. Ne ulaže se ni vodostaj ručnog očitanja koji ne smije u račun, ni
// kota vode dok letva nema kotu nule, ni bilješka uz njih (vodostajUlazi). Bilješka uz vodostaj vrijedi samo za
// vodostaj, pa izmjerena temperatura i protok istog očitanja ulaze
// (Odluke (19. 12. 2026.)).
func razvrstaj(o []models.Reading, u models.Umjerenje) (iz razvrstano, nisu nisuUlozena) {
	for _, r := range o {
		if nisu.preskoci(r) {
			continue
		}
		rucno := r.Source == models.ReadingSourceManual
		if vodostajUlazi(r) {
			iz.vodostaj(r, rucno, u)
		}
		iz.temperatura(r, rucno)
		iz.protok(r, rucno)
		iz.ulozeniID = append(iz.ulozeniID, r.ID.String())
	}
	return iz, nisu
}

// vodostaj razvrsta vodostaj očitanja i dodaje bilješku uz njega.
func (iz *razvrstano) vodostaj(r models.Reading, rucno bool, u models.Umjerenje) {
	if r.LevelCm != nil {
		iz.vodostajRed(r, rucno, u)
	}
	if r.Note != "" || r.VrstaBiljeske != "" {
		iz.biljeske = append(iz.biljeske, sBiljeskom{
			Vrijeme: r.MeasuredAt.UTC(), Vrsta: r.VrstaBiljeske, Tekst: r.Note, Tko: r.Observer})
	}
}

// vodostajRed svrstava vodostaj u odgovarajući niz. Preuzeto očitanje s
// vrijednošću uređaja (SirovoCm) ulaže umjerenu vrijednost uređaja u izvorni
// niz, a kad je ispravljeno po ručnom, ispravljeni vodostaj ide u zaseban niz.
func (iz *razvrstano) vodostajRed(r models.Reading, rucno bool, u models.Umjerenje) {
	kad := r.MeasuredAt.UTC()
	red := arhiva.Redak{Vrijeme: kad, Vrijednost: float64(*r.LevelCm)}
	switch {
	case r.Quality == models.QualityReconstructed:
		iz.preracunato = append(iz.preracunato, red)
	case rucno:
		// Čovjek pred letvom nije dojava. Podrijetlo se ne smije stopiti:
		// pri maloj vodi je ručno očitanje jedina neovisna provjera onoga
		// što telemetrija javlja.
		iz.rucno = append(iz.rucno, red)
	case r.SirovoCm != nil:
		uredjaj := float64(u.Umjeri(*r.SirovoCm))
		iz.mjereno = append(iz.mjereno, arhiva.Redak{Vrijeme: kad, Vrijednost: uredjaj})
		if uredjaj != red.Vrijednost {
			iz.ispravljeno = append(iz.ispravljeno, red)
		}
	default:
		iz.mjereno = append(iz.mjereno, red)
	}
}

// temperatura dodaje temperaturu vode i bilješku uz nju. Temperatura i
// izmjereni protok su mjerenja, ne preračun, pa idu pod ručni ili dojavni
// izvor. Preračunato ručno očitanje ovamo ne dolazi (preskoci), pa to
// vrijedi za uvezeno očitanje s rekonstruiranim vodostajem.
func (iz *razvrstano) temperatura(r models.Reading, rucno bool) {
	if r.TempC == nil {
		return
	}
	iz.dodaj("temperatura", rucno, arhiva.Redak{Vrijeme: r.MeasuredAt.UTC(), Vrijednost: *r.TempC})
	if r.TempNote != "" {
		iz.biljeske = append(iz.biljeske, sBiljeskom{Vrijeme: r.MeasuredAt.UTC(), Velicina: "temperatura", Tekst: r.TempNote, Tko: r.Observer})
	}
}

// protok dodaje izmjereni ili dojavljeni protok i bilješku uz njega. Protok
// izračunat našom krivuljom ne ulazi; ako je zamijenio protok izvora uz
// ispravljeni vodostaj, ulaže se protok izvora bez naše bilješke.
func (iz *razvrstano) protok(r models.Reading, rucno bool) {
	q := models.ProtokIzvora(r.FlowM3s, r.FlowMethod, r.FlowNote)
	if q == nil {
		return
	}
	iz.dodaj("protok", rucno, arhiva.Redak{Vrijeme: r.MeasuredAt.UTC(), Vrijednost: *q})
	if models.ProtokIzNaseKrivulje(r.FlowMethod, r.FlowNote) {
		return
	}
	tekst := r.FlowNote
	if r.FlowMethod != "" {
		tekst = strings.TrimSpace(models.FlowMethodLabel(r.FlowMethod) + "; " + tekst)
		tekst = strings.TrimSuffix(tekst, ";")
	}
	if tekst != "" {
		iz.biljeske = append(iz.biljeske, sBiljeskom{Vrijeme: r.MeasuredAt.UTC(), Velicina: "protok", Tekst: tekst, Tko: r.Observer})
	}
}

// nisuUlozena broji očitanja koja razvrstaj ne ulaže, po razlogu.
type nisuUlozena struct {
	sumnjivo, nepouzdanoRucno, kotaBezNule, bezVrijednosti int
}

// preskoci javlja da se očitanje ne ulaže i izbroji ga pod razlogom. Ručno
// s vodostajem koji ne smije u račun i kota bez kote nule broje se, a
// preskaču samo kad uz njih nema mjerenja koje ulazi.
func (n *nisuUlozena) preskoci(r models.Reading) bool {
	switch {
	case !r.HasLevel() && !mjerenjeUzVodostaj(r):
		n.bezVrijednosti++
	case r.Quality == models.QualityUncertain:
		n.sumnjivo++
	case r.JeKota():
		n.kotaBezNule++
		return r.Source == models.ReadingSourceManual && !models.KvalitetaRucnogPouzdana(r.Quality) || !mjerenjeUzVodostaj(r)
	case nepouzdanoRucno(r):
		n.nepouzdanoRucno++
		return !models.KvalitetaRucnogPouzdana(r.Quality) || !mjerenjeUzVodostaj(r)
	default:
		return false
	}
	return true
}

// mjerenjeUzVodostaj javlja ima li očitanje temperaturu ili izmjereni
// protok izvora, koji ulaze i kad vodostaj ne smije u račun.
func mjerenjeUzVodostaj(r models.Reading) bool {
	return r.TempC != nil || models.ProtokIzvora(r.FlowM3s, r.FlowMethod, r.FlowNote) != nil
}

// nepouzdanoRucno javlja da ručno očitanje ne ulazi kakvo jest
// (models.RucnoUlazi): kvaliteta mu nije pouzdana (preračunato, kvaliteta iz
// novijeg programa), pa ne ulazi cijelo, ili mu vodostaj ne smije u račun
// (procjena, nepouzdano, voda izvan letve, broj koji ne može biti vodostaj).
func nepouzdanoRucno(r models.Reading) bool {
	return r.Source == models.ReadingSourceManual && !models.RucnoUlazi(r.Quality, r.VrstaBiljeske, r.LevelCm)
}

// vodostajUlazi javlja ulazi li vodostaj očitanja s bilješkom uz njega.
// Ručnom je kvaliteta i vrsta bilješke pouzdana, a vodostaj, kad ga ima,
// moguć broj (models.RucnoZaRacun). Procjena bez broja ne ulazi ni kao
// bilješka. Kota vode ne ulazi ni ručna ni uvezena: arhiva drži centimetre na
// letvi, a preračuna se i uloži kad letva dobije kotu nule.
func vodostajUlazi(r models.Reading) bool {
	if r.JeKota() {
		return false
	}
	if r.Source != models.ReadingSourceManual {
		return true
	}
	cm := 0.0 // bez vodostaja sudi se po kvaliteti i vrsti
	if r.LevelCm != nil {
		cm = float64(*r.LevelCm)
	}
	return models.RucnoZaRacun(r.Quality, r.VrstaBiljeske, cm)
}

// izvanArhive javlja da očitanje ima vrijednost, a ne ide cijelo u arhivu
// (sumnjivo, nepouzdanoRucno ili kota bez kote nule): pospremanje ga ne traži u arhivi i ne
// briše ga iz baze, pa ono što nije uloženo ostaje u programu.
func izvanArhive(r models.Reading) bool {
	ima := r.HasLevel() || r.HasTemp() || r.HasFlow()
	return ima && (r.Quality == models.QualityUncertain || nepouzdanoRucno(r) || r.JeKota())
}

// zatecenaVrsta javlja pod kojom vrstom taj izvor već stoji u arhivi. Prazno
// bez greške znači da ga ondje nema (ili da datoteka arhive još ne postoji),
// pa se vrsta tek bira. Svaka druga greška čitanja vraća se da ulaganje stane
// umjesto da pogađanjem otvori drugi niz istog izvora. Kad je popis kvarova
// cijeli niz izvora odvojio u niz kvara, gradnja niz izvora makne, pa vrstu
// daje niz kvara. Vodostaj ima prednost, a bez njega vrijedi druga veličina
// istog izvora, jer sve stoje pod istom vrstom.
func zatecenaVrsta(arhivaPut, letva, izvor string) (string, error) {
	if arhivaPut == "" {
		return "", nil
	}
	if _, err := os.Stat(arhivaPut); errors.Is(err, os.ErrNotExist) {
		return "", nil
	}
	db, _ := sql.Open("sqlite", gocopdb.SamoZaCitanje(arhivaPut)) // upravljač je upisan, a datoteku otvara tek upit
	defer db.Close()
	var v string
	err := db.QueryRow(`SELECT vrsta FROM nizovi WHERE letva=? AND izvor IN (?, ?)
		ORDER BY izvor = ? DESC, velicina = 'vodostaj' DESC, zapisa DESC LIMIT 1`, letva, izvor, arhiva.Kvarni(izvor), izvor).Scan(&v)
	if errors.Is(err, sql.ErrNoRows) {
		return "", nil
	}
	if err != nil {
		log.Printf("ulaganje: čitanje vrste niza %s/%s iz arhive: %v", letva, izvor, err)
		return "", fmt.Errorf("arhiva se trenutačno ne da pročitati — pokušaj ponovno kad završi drugi posao")
	}
	return v, nil
}

// pogodiVrstu bira vrstu niza po gustoći očitanja. Jedno dnevno je jutarnje
// očitanje, više od toga je satni niz.
func pogodiVrstu(r []arhiva.Redak) string {
	if len(r) < 2 {
		return "jutarnji"
	}
	poredano := append([]arhiva.Redak(nil), r...)
	sort.Slice(poredano, func(a, b int) bool { return poredano[a].Vrijeme.Before(poredano[b].Vrijeme) })
	raspon := poredano[len(poredano)-1].Vrijeme.Sub(poredano[0].Vrijeme).Hours()
	if raspon <= 0 {
		return "jutarnji"
	}
	if float64(len(poredano))/(raspon/24) > 1.5 {
		return "satni"
	}
	return "jutarnji"
}

func biljeskeZa(letva, vrsta string, o []sBiljeskom) []models.ArhivaBiljeska {
	korak := "satni"
	if vrsta != "satni" {
		korak = "dnevni"
	}
	out := make([]models.ArhivaBiljeska, 0, len(o))
	for _, b := range o {
		velicina := b.Velicina
		if velicina == "" {
			velicina = "vodostaj"
		}
		out = append(out, models.ArhivaBiljeska{
			Letva: letva, Velicina: velicina, Korak: korak,
			Vrijeme: b.Vrijeme, Vrsta: b.Vrsta, Tekst: b.Tekst, Tko: b.Tko,
		})
	}
	return out
}

// upisiIzvorRucnog otvara mjesto ručnom očitanju u tablici izvora, uključeno.
// Nepoznat izvor inače ulazi isključen i čeka odluku — ali za ono što je naš
// čovjek očitao na letvi odluka je već donesena time što je upisano.
func upisiIzvorRucnog(arhivaPut, naziv string) error {
	db, err := sql.Open("sqlite", gocopdb.ZaPisanje(arhivaPut))
	if err != nil {
		return err
	}
	defer db.Close()
	_, err = db.Exec(`INSERT OR IGNORE INTO izvori (naziv, tocnost, red, ukljucen, napomena)
		VALUES (?, 1, 15, 1, 'očitanje s letve, upisano u programu; ispred telemetrije jer
			je čovjek pred letvom jedina neovisna provjera onoga što mjerilo javlja')`, naziv)
	return err
}

// PostajaPoSifri nalazi postaju po šifri letve.
func PostajaPoSifri(ctx context.Context, baza *sql.DB, sifra string) (models.Station, error) {
	var st models.Station
	var id string
	var odsjecak, nagib sql.NullFloat64
	err := baza.QueryRowContext(ctx, `SELECT id, code, name, umjerenje_odsjecak, umjerenje_nagib FROM stations WHERE lower(code)=lower(?)`,
		sifra).Scan(&id, &st.Code, &st.Name, &odsjecak, &nagib)
	if err == sql.ErrNoRows {
		return st, fmt.Errorf("postaja %q nije u registru", sifra)
	}
	if err != nil {
		return st, err
	}
	st.UmjerenjeOdsjecak, st.UmjerenjeNagib = decimalniIliNil(odsjecak), decimalniIliNil(nagib)
	st.ID, err = uuid.Parse(id)
	return st, err
}

// stupciUlaganja su stupci koje ulaganje čita iz očitanja. Što od njih ide
// u arhivu, mora biti u repository.StupciArhive: izmjena tih stupaca briše
// oznaku izdanja, pa se očitanje ulaže ponovno.
const stupciUlaganja = "id, measured_at, level_cm, sirovo_cm, temp_c, flow_m3s, temp_note, flow_method, flow_note, quality, source, observer, note, vrsta_biljeske, kota_cm, izdanje"

// ocitanjaZaUlaganje vraća ona koja još nisu uložena. Već uloženo se preskače:
// drugo ulaganje istoga ne bi ništa pokvarilo, ali bi ga drugi put označilo
// novim izdanjem i sakrilo kad je zapravo ušlo. Uz očitanja vraća i otisak
// stupaca arhive svakoga, po id-u (oznaciUlozeno).
func ocitanjaZaUlaganje(ctx context.Context, baza *sql.DB, stationID string,
	od, do time.Time) ([]models.Reading, map[string]string, error) {
	rows, err := baza.QueryContext(ctx, `
		SELECT `+stupciUlaganja+`, `+repository.OtisakArhive()+`
		FROM readings WHERE station_id = ? AND measured_at BETWEEN ? AND ?
		ORDER BY measured_at`, stationID, od.UTC(), do.UTC())
	if err != nil {
		return nil, nil, err
	}
	defer rows.Close()
	var out []models.Reading
	otisci := map[string]string{}
	for rows.Next() {
		var r models.Reading
		var id, otisak string
		var level, sirovo, kota sql.NullInt64
		var temp, flow sql.NullFloat64
		if err := rows.Scan(&id, &r.MeasuredAt, &level, &sirovo, &temp, &flow, &r.TempNote, &r.FlowMethod, &r.FlowNote, &r.Quality, &r.Source, &r.Observer,
			&r.Note, &r.VrstaBiljeske, &kota, &r.Izdanje, &otisak); err != nil {
			return nil, nil, err
		}
		if r.Izdanje != "" {
			continue // već uloženo
		}
		otisci[id] = otisak
		if level.Valid {
			v := int(level.Int64)
			r.LevelCm = &v
		}
		r.SirovoCm, r.KotaCm = brojIliNil(sirovo), brojIliNil(kota)
		if temp.Valid {
			v := temp.Float64
			r.TempC = &v
		}
		if flow.Valid {
			v := flow.Float64
			r.FlowM3s = &v
		}
		r.ID, _ = uuid.Parse(id)
		out = append(out, r)
	}
	return out, otisci, rows.Err()
}

// UNizu je jedan niz u arhivi i vrijednosti koje se u njemu traže.
type UNizu struct {
	Izvor    string
	Velicina string
	Vrsta    string
	Redci    []arhiva.Redak
}

// ProvjeriUArhivi broji koliko zadanih vrijednosti nema u arhivi, i to u
// vlastitom nizu, na vlastitom trenutku i s vlastitom vrijednošću.
//
// Prva izvedba je gledala samo postoji li u spojenom nizu bilo kakav zapis iste
// letve i trenutka. To ne dokazuje ono što tvrdi: spoj po trenutku drži jednu
// vrijednost, onu najtočnijeg izvora, pa naše očitanje može izgubiti sudar a
// provjera svejedno prođe. Kroz tu rupu bi prošao i dvostruki sat pri povratku
// na zimsko vrijeme, gdje dopuna dva zapisa sažme u jedan: vrijednost bi
// nestala iz stabla, u spoju bi na tom trenutku stajao netko drugi, i original
// bi se obrisao iz operative.
//
// Zato se gleda sirova tablica ocitanja kroz identitet niza — letva, izvor,
// veličina, vrsta — i traži se baš ta vrijednost. Vrijednost koju popis
// kvarova pogađa gradnja odvoji u niz kvara istog izvora (arhiva.Kvarni):
// ondje je u arhivi, samo ne ulazi u spoj, pa se traži i u njemu.
func ProvjeriUArhivi(put, letva string, nizovi []UNizu) (int, error) {
	a, err := sql.Open("sqlite", gocopdb.SamoZaCitanje(put))
	if err != nil {
		return 0, err
	}
	defer a.Close()

	nedostaje := 0
	for _, n := range nizovi {
		k, err := nedostajeUNizu(a, letva, n)
		nedostaje += k
		if err != nil {
			return nedostaje, err
		}
	}
	return nedostaje, nil
}

// nedostajeUNizu broji vrijednosti niza n kojih nema ni u njegovom nizu ni u
// njegovom nizu kvara.
func nedostajeUNizu(a *sql.DB, letva string, n UNizu) (int, error) {
	if len(n.Redci) == 0 {
		return 0, nil
	}
	idovi, err := idoviNiza(a, letva, n)
	if err != nil {
		return 0, err
	}
	nedostaje := 0
	for _, r := range n.Redci {
		ima, err := uNizovima(a, idovi, r)
		if err != nil {
			return nedostaje, err
		}
		if !ima {
			nedostaje++
		}
	}
	return nedostaje, nil
}

// idoviNiza su oznake niza n i njegova niza kvara koji postoje u arhivi.
// Bez ijednog nijedna vrijednost niza nije u arhivi.
func idoviNiza(a *sql.DB, letva string, n UNizu) ([]int64, error) {
	var idovi []int64
	for _, izvor := range []string{n.Izvor, arhiva.Kvarni(n.Izvor)} {
		var id int64
		err := a.QueryRow(`SELECT id FROM nizovi WHERE letva=? AND izvor=? AND velicina=? AND vrsta=?`,
			letva, izvor, n.Velicina, n.Vrsta).Scan(&id)
		if err == sql.ErrNoRows {
			continue
		}
		if err != nil {
			return nil, err
		}
		idovi = append(idovi, id)
	}
	return idovi, nil
}

// uNizovima javlja stoji li vrijednost r na svom trenutku u jednom od nizova.
func uNizovima(a *sql.DB, idovi []int64, r arhiva.Redak) (bool, error) {
	for _, id := range idovi {
		var k int
		// Vrijednosti su cjelobrojni centimetri pisani kao realan broj;
		// usporedba ide preko razlike, ne preko jednakosti.
		if err := a.QueryRow(`SELECT count(*) FROM ocitanja
			WHERE niz=? AND vrijeme=? AND abs(vrijednost - ?) < 0.001`,
			id, r.Vrijeme.Unix(), r.Vrijednost).Scan(&k); err != nil {
			return false, err
		}
		if k > 0 {
			return true, nil
		}
	}
	return false, nil
}

// oznaciUlozeno upisuje oznaku izdanja očitanjima ids, ali samo onima kojima
// je otisak stupaca arhive isti kao kad ih je ulaganje pročitalo (otisci, po
// id-u). Očitanje koje je razmjena ili korisnik u međuvremenu promijenio
// ostaje bez oznake: u arhivi je stara vrijednost, pa ga iduće ulaganje
// uzima ponovno, a pospremanje ga dotad ne briše.
func oznaciUlozeno(ctx context.Context, baza *sql.DB, ids []string, otisci map[string]string, oznaka string) (int, error) {
	tx, err := baza.BeginTx(ctx, nil)
	if err != nil {
		return 0, err
	}
	defer tx.Rollback()
	n := 0
	for _, id := range ids {
		res, err := tx.ExecContext(ctx, `UPDATE readings SET izdanje=?, updated_at=? WHERE id=? AND `+repository.OtisakArhive()+` = ?`,
			oznaka, time.Now().UTC(), id, otisci[id])
		if err != nil {
			return n, err
		}
		k, _ := res.RowsAffected()
		n += int(k)
	}
	return n, tx.Commit()
}
