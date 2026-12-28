package plato

import (
	"cmp"
	"context"
	"crypto/sha256"
	"database/sql"
	"errors"
	"fmt"
	"log"
	"maps"
	"os"
	"slices"
	"strings"
	"sync"
	"time"

	"gocop/internal/models"
	"gocop/internal/skok"
)

// Stanje kvara računa se na čvoru iz očitanja koja ima (Odluke
// (25. 10. 2026.)): ne sprema se i ne putuje razmjenom, jer ga svaki čvor iz
// istih očitanja izračuna jednako.
const (
	// ProzorStanja: stranica letve gleda automatska očitanja zadnja dva
	// tjedna. Kvar koji je počeo prije toga traži se unatrag (Kvarovi).
	ProzorStanja = 14 * 24 * time.Hour
	// NajdaljeUnatrag: početak kvara traži se najviše toliko prije zadnjeg
	// očitanja, po ProzorStanja odjednom. Siga je u rujnu i listopadu 2026.
	// stajala 30 dana; kvar koji je počeo još ranije opisan je „barem od”.
	NajdaljeUnatrag = 60 * 24 * time.Hour
	// StanjeVrijedi: izračunato stanje letve vrijedi pet minuta, da popis
	// letvi pri svakom otvaranju ne čita očitanja svih susjeda.
	StanjeVrijedi = 5 * time.Minute
	// RegistarVrijedi: letve iz registra čitaju se iznova svakih deset
	// minuta (nova letva, promijenjena stacionaža).
	RegistarVrijedi = 10 * time.Minute
)

// Procjenitelj prepoznaje kvar mjerila iz očitanja u bazi čvora, uz
// svojstva naučena iz arhive.
type Procjenitelj struct {
	ocitanja *sql.DB // baza čvora: readings, stations, structures
	arhiva   *sql.DB // arhiva vodostaja; nil kad je nema
	// imaArhivu javlja postoji li datoteka arhive (PostaviArhivu); nil kad
	// arhiva koja je zadana sigurno postoji.
	imaArhivu func() bool
	pragovi   *skok.Pragovi
	// dodatni su susjedi koje registar ne zna (druga obala, rekonstrukcija
	// prognoze), po šifri letve.
	dodatni map[string][]string
	sada    func() time.Time
	// ucenjeZaDokument je UcenjeZaDokument; test ga skrati
	ucenjeZaDokument time.Duration
	// stara daje očitanja koja baza čvora više nema (PostaviStaraOcitanja);
	// nil kad ih nitko ne daje.
	stara StaraOcitanja

	// uciMu: iz arhive uči samo jedan u isto vrijeme (priprema pri
	// pokretanju, stranica, prognoza), a tko čeka, nauči se iz pamćenja.
	uciMu sync.Mutex

	mu       sync.Mutex
	svojstva map[string]Svojstva
	vlastita map[string]Svojstva
	stanice  []Stanica
	citano   time.Time
	stanja   map[string]zapamceno
	uci      map[string]bool // letve čija se svojstva uče u pozadini
	// otisak je otisak arhive i oznaka iz kojih je naučeno (otisakUcenja),
	// novi otisak koji se uči iznova, a provjereno sat (od epohe) kad je
	// otisak zadnji put gledan.
	otisak     string
	novi       string
	provjereno int64
	iznova     bool // svojstva se uče iznova u pozadini (uciIznova)
	// ponovi su letve kojima učenje iznova nije uspjelo; uče se opet idući
	// sat, same, a dotad vrijede njihova stara svojstva.
	ponovi zaPonoviti
}

// zaPonoviti su letve kojima se svojstva i vlastita svojstva uče iznova.
type zaPonoviti struct{ svojstva, vlastita []string }

func (z zaPonoviti) prazno() bool { return len(z.svojstva)+len(z.vlastita) == 0 }

// zapamceno je stanje letve izračunato u kad, uz ručne oznake kvara kakve su
// tada bile.
type zapamceno struct {
	kvar   *Kvar
	kad    time.Time
	oznake []Oznaka
}

// vrijedi javlja smije li se zapamćeno stanje još uzeti: nije prošlo
// StanjeVrijedi, a oznake kvara su i sada iste.
func (z zapamceno) vrijedi(sada time.Time, oznake []Oznaka) bool {
	return sada.Sub(z.kad) < StanjeVrijedi && slices.EqualFunc(z.oznake, oznake, Oznaka.ista)
}

// Novi daje procjenitelja nad bazom čvora i arhivom (smije biti nil).
func Novi(ocitanja, arhiva *sql.DB, pragovi *skok.Pragovi, dodatni map[string][]string) *Procjenitelj {
	return &Procjenitelj{ocitanja: ocitanja, arhiva: arhiva, pragovi: pragovi, dodatni: dodatni, sada: time.Now,
		ucenjeZaDokument: UcenjeZaDokument, svojstva: map[string]Svojstva{}, vlastita: map[string]Svojstva{}, stanja: map[string]zapamceno{},
		uci: map[string]bool{}}
}

// registar su letve iz registra, pročitane najviše RegistarVrijedi prije.
func (p *Procjenitelj) registar(ctx context.Context) ([]Stanica, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.stanice != nil && p.sada().Sub(p.citano) < RegistarVrijedi {
		return p.stanice, nil
	}
	s, err := citajRegistar(ctx, p.ocitanja)
	if err != nil {
		return nil, err
	}
	p.stanice, p.citano = s, p.sada()
	return s, nil
}

// citajRegistar čita letve: šifru, ime, vodu, stacionažu, oznaku kote, je
// li vodomjer uz ustavu ili crpnu stanicu i gornju granicu za automatske
// izvore (iz najvišeg zabilježenog vodostaja i pragova obrane).
func citajRegistar(ctx context.Context, baza *sql.DB) ([]Stanica, error) {
	rows, err := baza.QueryContext(ctx, `SELECT s.id, s.code, s.name, s.watercourse_code, s.stationing, s.kota_nm,
		EXISTS(SELECT 1 FROM structures o WHERE o.station_id = s.id AND o.kind IN ('USTAVA', 'CRPNA_STANICA')),
		s.record_cm, s.record_raw, s.extremes,
		s.prep_cm, s.prep_raw, s.regular_cm, s.regular_raw, s.emergency_cm, s.emergency_raw, s.state_cm, s.state_raw,
		s.zero_datum, s.zero_datum_system
		FROM stations s`)
	if err != nil {
		return nil, fmt.Errorf("registar letvi: %w", err)
	}
	defer rows.Close()
	out := []Stanica{}
	for rows.Next() {
		var s Stanica
		var z zapisNajviseg
		if err := rows.Scan(append([]any{&s.ID, &s.Sifra, &s.Ime, &s.Voda, &s.Stacionaza, &s.KotaNM, &s.UzObjekt}, z.stupci()...)...); err != nil {
			return nil, fmt.Errorf("registar letvi: %w", err)
		}
		s.Granica, s.Pragovi = z.granica(s.KotaNM), z.pragovi(s.KotaNM)
		out = append(out, s)
	}
	return out, rows.Err()
}

// stanica je letva iz registra; letva koje u registru nema ima samo šifru.
func (p *Procjenitelj) stanica(ctx context.Context, sifra string) (Stanica, error) {
	stanice, err := p.registar(ctx)
	if err != nil {
		return Stanica{}, err
	}
	if i := slices.IndexFunc(stanice, func(s Stanica) bool { return s.Sifra == sifra }); i >= 0 {
		return stanice[i], nil
	}
	return Stanica{Sifra: sifra}, nil
}

// Ime je naziv letve iz registra, a šifra kad je nema.
func (p *Procjenitelj) Ime(ctx context.Context, sifra string) string {
	if s, err := p.stanica(ctx, sifra); err == nil && s.Ime != "" {
		return s.Ime
	}
	return sifra
}

// Sifra je šifra letve s ID-om postaje; prazno kad je nema.
func (p *Procjenitelj) Sifra(ctx context.Context, id string) string {
	stanice, err := p.registar(ctx)
	if err != nil {
		return ""
	}
	if i := slices.IndexFunc(stanice, func(s Stanica) bool { return s.ID == id }); i >= 0 {
		return stanice[i].Sifra
	}
	return ""
}

// susjediLetve su šifre susjeda: iz registra, pa dodatni, bez izuzetih i
// bez ponavljanja.
func (p *Procjenitelj) susjediLetve(sifra string, stanice []Stanica) []string {
	out := SusjediIzRegistra(sifra, stanice)
	for _, d := range p.dodatni[sifra] {
		i := slices.IndexFunc(stanice, func(s Stanica) bool { return s.Sifra == d })
		if !slices.Contains(out, d) && (i < 0 || !stanice[i].Izuzeta()) {
			out = append(out, d)
		}
	}
	return out
}

// Svojstva letve: prag skoka, a iz arhive trajanje, raspon i pragovi
// susjeda. Naučeno se pamti do gašenja programa (kao prag skoka); kad se
// arhiva ne da pročitati, vrijede zadane vrijednosti i ne pamte se, pa se
// idući put pokuša opet. Kad se arhiva promijeni, uči se iznova
// (provjeriArhivu).
func (p *Procjenitelj) Svojstva(ctx context.Context, sifra string) (Svojstva, error) {
	s, _, err := p.svojstvaIUcenje(ctx, sifra) // bez arhive vrijede zadana svojstva, a pokuša se opet
	return s, err
}

// svojstvaIUcenje su Svojstva s greškom učenja (uciSvojstva), za onoga tko
// uz zadana svojstva ne smije ništa zaključiti.
func (p *Procjenitelj) svojstvaIUcenje(ctx context.Context, sifra string) (s Svojstva, ucenje, err error) {
	if s, ima := p.zapamcena(p.svojstva, sifra); ima {
		return s, nil, nil
	}
	p.uciMu.Lock()
	defer p.uciMu.Unlock()
	if s, ima := p.zapamcena(p.svojstva, sifra); ima {
		return s, nil, nil
	}
	return p.uciSvojstva(ctx, sifra)
}

// uciSvojstva uči svojstva letve iz arhive i pamti ih kad se arhiva i
// oznake daju pročitati. err je greška registra, a ucenje greška arhive ili
// oznaka, uz koju vrijede zadana svojstva koja se ne pamte. Zove se pod
// uciMu.
func (p *Procjenitelj) uciSvojstva(ctx context.Context, sifra string) (s Svojstva, ucenje, err error) {
	stanice, err := p.registar(ctx)
	if err != nil {
		return Svojstva{}, nil, err
	}
	s, ucenje = p.nauci(ctx, sifra, p.susjediLetve(sifra, stanice))
	if ucenje == nil {
		p.zapamti(p.svojstva, sifra, s)
	}
	return s, ucenje, nil
}

// Vlastita su svojstva letve bez susjeda: trajanje, raspon i prag skoka.
// Po njima se iz očitanja susjeda izbaci njegov vlastiti kvar, da susjed u
// kvaru ne potvrdi kvar letve (radar Orešca koji skače između 48 i −372 cm
// „pomaknuo” bi se za 420 cm uz potok koji miruje).
func (p *Procjenitelj) Vlastita(ctx context.Context, sifra string) Svojstva {
	if s, ima := p.zapamcena(p.vlastita, sifra); ima {
		return s
	}
	p.uciMu.Lock()
	defer p.uciMu.Unlock()
	if s, ima := p.zapamcena(p.vlastita, sifra); ima {
		return s
	}
	s, _ := p.uciVlastita(ctx, sifra) // bez arhive vrijede zadana svojstva, a pokuša se opet
	return s
}

// uciVlastita uči vlastita svojstva letve iz arhive i pamti ih kad se
// arhiva dala pročitati. Zove se pod uciMu.
func (p *Procjenitelj) uciVlastita(ctx context.Context, sifra string) (Svojstva, error) {
	niz, err := p.izArhiveBezOznaka(ctx, sifra)
	s := vlastitaIzNiza(niz, p.pragovi.Za(sifra))
	if err == nil {
		p.zapamti(p.vlastita, sifra, s)
	}
	return s, err
}

// vlastitaIzNiza su svojstva letve bez susjeda iz njezina niza u arhivi.
func vlastitaIzNiza(niz []Tocka, prag float64) Svojstva {
	return Svojstva{Trajanje: TrajanjeIzNiza(niz), Raspon: RasponIzNiza(niz), Prag: prag}
}

func (p *Procjenitelj) zapamcena(m map[string]Svojstva, sifra string) (Svojstva, bool) {
	p.provjeriArhivu()
	p.mu.Lock()
	defer p.mu.Unlock()
	s, ima := m[sifra]
	return s, ima
}

// provjeriArhivu uči naučeno iznova kad se promijenila arhiva ili ručne
// oznake kvara (Odluke (19. 12. 2026.)): gradnja je iz arhive mogla
// izdvojiti sate kvara, paket donijeti nove godine, a nova, zatvorena,
// obrisana ili razmjenom stigla oznaka mijenja sate koji ne uče. Otisak se
// gleda najviše jednom na sat. Dok se svojstva uče iznova u pozadini,
// vrijede stara, i vlastita svojstva susjeda, pa ni stranica ni prognoza
// ne čekaju.
func (p *Procjenitelj) provjeriArhivu() {
	if p.arhiva == nil || !p.naRedu() {
		return
	}
	otisak := p.otisakUcenja()
	p.mu.Lock()
	defer p.mu.Unlock()
	if !p.zaUcenjeIznova(otisak) {
		return
	}
	p.novi = otisak
	if p.iznova {
		return // uciIznova vidi novi otisak kad završi
	}
	p.iznova = true
	go p.uciIznova()
}

// zaUcenjeIznova javlja treba li učiti iznova uz otisak: kad se otisak
// promijenio ili kad koja letva čeka ponovni pokušaj. Prvi pogled samo
// zapamti otisak. Zove se pod p.mu.
func (p *Procjenitelj) zaUcenjeIznova(otisak string) bool {
	switch {
	case otisak == "":
		return false
	case p.otisak == "": // prvi pogled: uči se iz onoga što jest
		p.otisak = otisak
		return false
	}
	return otisak != p.otisak || !p.ponovi.prazno()
}

// naRedu javlja je li otisak vrijeme ponovno pogledati: prvi put u satu.
func (p *Procjenitelj) naRedu() bool {
	sat := p.sada().Unix() / 3600
	p.mu.Lock()
	defer p.mu.Unlock()
	if sat == p.provjereno {
		return false
	}
	p.provjereno = sat
	return true
}

// uciIznova uči iznova za otisak p.novi: sve naučeno kad se otisak
// promijenio, a inače samo letve kojima učenje zadnji put nije uspjelo.
// Otisak se zapamti nakon učenja, pa letve koje su uspjele ne uče se
// iznova svaki sat. One koje nisu uspjele uče se opet idući sat, same, a
// dotad vrijede njihova stara svojstva (nalaz pregleda #1117). Ako se
// otisak dok se uči promijenio, uči se opet.
func (p *Procjenitelj) uciIznova() {
	for {
		p.mu.Lock()
		otisak, letve := p.novi, p.ponovi
		if otisak != p.otisak {
			letve = p.svaNaucena()
		}
		p.mu.Unlock()
		neuspjele := p.nauciIznova(letve)
		p.mu.Lock()
		p.otisak, p.ponovi = otisak, neuspjele
		if p.novi == otisak {
			p.iznova = false
			p.mu.Unlock()
			return
		}
		p.mu.Unlock()
	}
}

// svaNaucena su sve letve s naučenim svojstvima i vlastitim svojstvima.
// Zove se pod p.mu.
func (p *Procjenitelj) svaNaucena() zaPonoviti {
	return zaPonoviti{svojstva: slices.Sorted(maps.Keys(p.svojstva)), vlastita: slices.Sorted(maps.Keys(p.vlastita))}
}

// nauciIznova uči iznova svojstva zadanih letvi, jednu po jednu, da letva
// koja svojstva još nema ne čeka sve ostale, pa zadana vlastita svojstva
// letvi koje nisu naučene uz njih. Vraća letve kojima učenje nije uspjelo.
func (p *Procjenitelj) nauciIznova(letve zaPonoviti) zaPonoviti {
	var neuspjele zaPonoviti
	ostale := map[string]bool{}
	for _, sifra := range letve.vlastita {
		ostale[sifra] = true
	}
	for _, sifra := range letve.svojstva {
		p.uciMu.Lock()
		s, ucenje, err := p.uciSvojstva(context.Background(), sifra)
		p.uciMu.Unlock()
		if err = cmp.Or(err, ucenje); err != nil {
			log.Printf("kvar mjerila %s: svojstva se ne daju naučiti iznova: %v", sifra, err)
			neuspjele.svojstva = append(neuspjele.svojstva, sifra)
			continue
		}
		delete(ostale, sifra)
		for _, n := range s.Susjedi {
			delete(ostale, n.Letva)
		}
	}
	for _, sifra := range slices.Sorted(maps.Keys(ostale)) {
		p.uciMu.Lock()
		_, err := p.uciVlastita(context.Background(), sifra)
		p.uciMu.Unlock()
		if err != nil {
			log.Printf("kvar mjerila %s: vlastita svojstva se ne daju naučiti iznova: %v", sifra, err)
			neuspjele.vlastita = append(neuspjele.vlastita, sifra)
		}
	}
	return neuspjele
}

func (p *Procjenitelj) zapamti(m map[string]Svojstva, sifra string, s Svojstva) {
	p.mu.Lock()
	defer p.mu.Unlock()
	m[sifra] = s
}

// nauci računa svojstva iz arhive. Greška znači da se arhiva ili oznake
// letve ili kojeg susjeda nisu dale pročitati; tada su susjedi zadani.
func (p *Procjenitelj) nauci(ctx context.Context, sifra string, susjedi []string) (Svojstva, error) {
	niz, err := p.izArhiveBezOznaka(ctx, sifra)
	s := vlastitaIzNiza(niz, p.pragovi.Za(sifra))
	if err != nil {
		s.Susjedi = zadaniSusjedi(susjedi)
		return s, err
	}
	p.zapamti(p.vlastita, sifra, s)
	for _, n := range susjedi {
		nn, err := p.izArhiveBezOznaka(ctx, n)
		if err != nil {
			s.Susjedi = zadaniSusjedi(susjedi)
			return s, err
		}
		vn := vlastitaIzNiza(nn, p.pragovi.Za(n))
		p.zapamti(p.vlastita, n, vn)
		s.Susjedi = append(s.Susjedi, Susjed{Letva: n, Prag: PragSusjeda(niz, nn, s.Trajanje), Raspon: vn.Raspon})
	}
	return s, nil
}

// izArhive je satni niz letve iz arhive; bez arhive prazan.
func (p *Procjenitelj) izArhive(ctx context.Context, sifra string) ([]Tocka, error) {
	if p.arhiva == nil {
		return nil, nil
	}
	return NizIzArhive(ctx, p.arhiva, sifra)
}

// izArhiveBezOznaka je niz letve iz arhive bez sati pod ručnim oznakama
// kvara (Odluke (19. 12. 2026.)): sati u kojima je mjerni uređaj bio u
// kvaru ne uče ni trajanje mirovanja, ni raspon, ni prag susjeda. Gradnja
// ih iz arhive izdvaja tek iduće noći, a na drugim računalima s paketom.
func (p *Procjenitelj) izArhiveBezOznaka(ctx context.Context, sifra string) ([]Tocka, error) {
	niz, err := p.izArhive(ctx, sifra)
	if err != nil || len(niz) == 0 {
		return niz, err
	}
	oznake, err := p.oznake(ctx, sifra)
	if err != nil {
		return nil, err
	}
	return bezOznaka(niz, oznake), nil
}

// bezOznaka su točke niza izvan svih oznaka.
func bezOznaka(niz []Tocka, oznake []Oznaka) []Tocka {
	if len(oznake) == 0 {
		return niz
	}
	return slices.DeleteFunc(slices.Clone(niz), func(t Tocka) bool {
		return slices.ContainsFunc(oznake, func(o Oznaka) bool { return o.Pokriva(t.Kad) })
	})
}

// otisakUcenja je otisak arhive i ručnih oznaka kvara; prazan kad se jedan
// od njih ne zna.
func (p *Procjenitelj) otisakUcenja() string {
	a, o := otisakArhive(p.arhiva), otisakOznaka(p.ocitanja)
	if a == "" || o == "" {
		return ""
	}
	return a + "|" + o
}

// otisakOznaka je sažetak svih ručnih oznaka kvara: mijenja se s novom,
// zatvorenom, obrisanom ili izmijenjenom oznakom, i onom koja je razmjenom
// stigla sa starijim vremenom izmjene. Prazan je kad se oznake ne daju
// pročitati.
func otisakOznaka(baza *sql.DB) string {
	var n int
	var sve string
	if err := baza.QueryRow(`SELECT count(*), coalesce(group_concat(id || ';' || od || ';' || coalesce(do_, '') || ';' || updated_at, '|'), '')
		FROM (SELECT id, od, do_, updated_at FROM kvarovi_uredjaja ORDER BY id)`).Scan(&n, &sve); err != nil {
		return ""
	}
	return fmt.Sprintf("%d/%x", n, sha256.Sum256([]byte(sve)))
}

// otisakArhive je veličina i vrijeme izmjene datoteke arhive i njezina
// zapisnika; prazan kad se datoteka ne zna. Mijenja se i kad SQLite pri
// zatvaranju zadnje veze prepiše zapisnik u bazu; tada se iznova uči iz
// istih podataka, pa krivog učenja nema.
func otisakArhive(arhiva *sql.DB) string {
	var redni int
	var ime, put string
	if err := arhiva.QueryRow(`PRAGMA database_list`).Scan(&redni, &ime, &put); err != nil || put == "" {
		return ""
	}
	var b strings.Builder
	for _, f := range []string{put, put + "-wal"} {
		if fi, err := os.Stat(f); err == nil {
			fmt.Fprintf(&b, "%d/%d;", fi.Size(), fi.ModTime().UnixNano())
		} else {
			b.WriteString("-;")
		}
	}
	return b.String()
}

// zadaniSusjedi su susjedi bez naučenog praga (BezPraga) i bez raspona.
func zadaniSusjedi(sifre []string) []Susjed {
	out := make([]Susjed, len(sifre))
	for i, s := range sifre {
		out[i] = Susjed{Letva: s, Prag: BezPraga}
	}
	return out
}

// StaraOcitanja su očitanja letve (po ID-u iz registra) od od do do koja
// baza čvora više nema jer ih drži arhiva vodostaja.
type StaraOcitanja func(ctx context.Context, stanicaID string, od, do time.Time) ([]models.Reading, error)

// PostaviStaraOcitanja daje procjenitelju očitanja obrisana iz baze čvora.
// Bez njih izvoz izdanja starijeg od roka brisanja ne bi vidio susjeda, pa
// ni kvar koji potvrđuje samo susjed. Postavlja se prije prve upotrebe.
func (p *Procjenitelj) PostaviStaraOcitanja(f StaraOcitanja) { p.stara = f }

// upitOcitanja čita automatska očitanja letve iz kazala
// idx_readings_uredjaj, bez čitanja samih redaka: popis letava ih traži za
// svaku letvu i njezine susjede. Da baza to kazalo smije uzeti, izvor mora
// pisati u upitu isto kao u njemu, a ne kao parametar. Znak + ispred
// vremena ne da joj da zbog poretka uzme drugo kazalo. Od očitanja istog
// trenutka prvo je ono koje je upisano kasnije. Uvezena kota na letvi bez
// kote nule ne ulazi (bezKote).
var upitOcitanja = `SELECT o.measured_at, o.level_cm
	FROM readings o JOIN stations s ON s.id = o.station_id
	WHERE s.code = ? AND o.measured_at >= ? AND o.measured_at <= ?
		AND o.level_cm IS NOT NULL AND o.source <> '` + models.ReadingSourceManual + `'` + bezKote + `
	ORDER BY +o.measured_at, o.rowid DESC`

// bezKote izostavlja vodostaj koji je kota vode: nije ga poslao mjerni
// uređaj, nego ga je operater uvezao iz tablice na letvi bez kote nule. Letva
// koja kotu vodi uvijek (kota_nm) ostaje. Broj sam kaže da je kota, pa se
// čita iz istog kazala.
var bezKote = fmt.Sprintf(` AND NOT (s.kota_nm = 0 AND o.level_cm BETWEEN %d AND %d)`, models.KotaNajmanjeCm, models.KotaNajviseCm)

// Ocitanja su automatska očitanja vodostaja letve od od do do (ručno
// upisana ne: čovjek ne zaglavi), svedena na pune sate i bez lažnih
// skokova. Sati koje baza čvora više nema dopune se iz arhive
// (dopuniStarima).
func (p *Procjenitelj) Ocitanja(ctx context.Context, sifra string, od, do time.Time) ([]Tocka, error) {
	rows, err := p.ocitanja.QueryContext(ctx, upitOcitanja, sifra, od.UTC(), do.UTC())
	if err != nil {
		return nil, fmt.Errorf("očitanja %s: %w", sifra, err)
	}
	defer rows.Close()
	var sirovo []Tocka
	for rows.Next() {
		var t Tocka
		var cm int64
		if err := rows.Scan(&t.Kad, &cm); err != nil {
			return nil, fmt.Errorf("očitanja %s: %w", sifra, err)
		}
		sirovo = append(sirovo, Tocka{Kad: t.Kad, Cm: float64(cm)})
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("očitanja %s: %w", sifra, err)
	}
	return p.ocistiOcitanja(ctx, sifra, od, do, sirovo)
}

// ocistiOcitanja odbacuje vodostaje izvan mogućeg raspona, dopunjuje
// nedostajuće sate iz arhive (StaraOcitanja), svodi na pune sate i miče
// lažne skokove. Istu funkciju zovu i Ocitanja i skupni put (Stanja).
func (p *Procjenitelj) ocistiOcitanja(ctx context.Context, sifra string, od, do time.Time, sirovo []Tocka) ([]Tocka, error) {
	uRasponu := make([]Tocka, 0, len(sirovo))
	for _, t := range sirovo {
		if models.VodostajURasponu(t.Cm, false) {
			uRasponu = append(uRasponu, t)
		}
	}
	uRasponu, err := p.dopuniStarima(ctx, sifra, od, do, uRasponu)
	if err != nil {
		return nil, fmt.Errorf("očitanja %s iz arhive: %w", sifra, err)
	}
	return BezSkokova(PoSatu(uRasponu), p.pragovi.Za(sifra)), nil
}

// dopuniStarima dodaje točkama automatska očitanja iz arhive (StaraOcitanja)
// za sate u kojima baza čvora nema nijednog, redom vremena.
func (p *Procjenitelj) dopuniStarima(ctx context.Context, sifra string, od, do time.Time, sirovo []Tocka) ([]Tocka, error) {
	if p.stara == nil {
		return sirovo, nil
	}
	st, err := p.stanica(ctx, sifra)
	if err != nil || st.ID == "" {
		return sirovo, err
	}
	stara, err := p.stara(ctx, st.ID, od, do)
	if err != nil {
		return nil, err
	}
	return dodajStara(sirovo, stara, od, do), nil
}

// dodajStara dodaje točkama očitanja iz arhive u satima koje točke nemaju,
// unutar [od, do], i vraća ih poredane po vremenu.
func dodajStara(sirovo []Tocka, stara []models.Reading, od, do time.Time) []Tocka {
	ima := make(map[int64]bool, len(sirovo))
	for _, t := range sirovo {
		ima[t.Kad.Unix()/3600] = true
	}
	dodano := false
	for _, rd := range stara {
		if !staroZaDopunu(rd, od, do) || ima[rd.MeasuredAt.Unix()/3600] {
			continue
		}
		sirovo = append(sirovo, Tocka{Kad: rd.MeasuredAt.UTC(), Cm: float64(*rd.LevelCm)})
		dodano = true
	}
	if dodano {
		slices.SortStableFunc(sirovo, func(a, b Tocka) int { return a.Kad.Compare(b.Kad) })
	}
	return sirovo
}

// staroZaDopunu javlja smije li očitanje iz arhive u dopunu: ima vodostaj u
// rasponu, nije ručno i unutar je [od, do].
func staroZaDopunu(rd models.Reading, od, do time.Time) bool {
	return rd.LevelCm != nil && rd.Source != models.ReadingSourceManual && !rd.MeasuredAt.Before(od) &&
		!rd.MeasuredAt.After(do) && models.VodostajURasponu(float64(*rd.LevelCm), false)
}

// Kvarovi su kvarovi mjerila u automatskim očitanjima letve (satnima, po
// vremenu, bez lažnih skokova), uz očitanja susjeda iz baze čvora. Kad
// točke počinju usred mogućeg kvara, njegov početak traži se u starijim
// očitanjima (sPocetkom), pa kvar smije početi prije prve točke. Izuzeta
// letva (ustava, elektrana, akumulacija) nema automatski prepoznatih
// kvarova. Uz njih su kvarovi po ručnim oznakama (sOznakama), i na izuzetoj
// letvi. Kad automatsko prepoznavanje ne uspije, uz grešku vraća kvarove po
// ručnim oznakama: operater ih je stavio i vrijede i bez njega. Kad se ne
// daju pročitati same oznake, greška je ErrOznake i kvarova nema.
func (p *Procjenitelj) Kvarovi(ctx context.Context, sifra string, tocke []Tocka) ([]Kvar, error) {
	return p.kvaroviUz(ctx, sifra, tocke, p.Svojstva)
}

// kvaroviUz su Kvarovi uz svojstva letve koja daje svojstva.
func (p *Procjenitelj) kvaroviUz(ctx context.Context, sifra string, tocke []Tocka, svojstva dajeSvojstva) ([]Kvar, error) {
	oznake, err := p.oznake(ctx, sifra)
	if err != nil {
		return nil, err
	}
	kvarovi, err := p.automatski(ctx, sifra, tocke, svojstva, p.Ocitanja)
	return sOznakama(kvarovi, oznake, tocke, p.sada()), err
}

// dajeSvojstva daje svojstva letve ili grešku, uz koju se kvar ne traži.
type dajeSvojstva func(ctx context.Context, sifra string) (Svojstva, error)

// citacOcitanja daje očišćena satna očitanja letve u [od, do], istog potpisa
// kao Procjenitelj.Ocitanja.
type citacOcitanja func(ctx context.Context, sifra string, od, do time.Time) ([]Tocka, error)

// automatski su kvarovi koje Prepoznaj nađe u točkama letve; citaj čita
// očitanja susjeda (p.Ocitanja ili skupni čitač).
func (p *Procjenitelj) automatski(ctx context.Context, sifra string, tocke []Tocka, svojstva dajeSvojstva, citaj citacOcitanja) ([]Kvar, error) {
	st, err := p.stanica(ctx, sifra)
	if err != nil || len(tocke) == 0 || st.Izuzeta() {
		return nil, err
	}
	s, err := svojstva(ctx, sifra)
	if err != nil {
		return nil, err
	}
	tocke, nedovrseno, err := p.sPocetkom(ctx, sifra, tocke, s)
	if err != nil {
		return nil, err
	}
	nizovi, err := p.nizoviSusjeda(ctx, s.Susjedi, tocke[0].Kad.Add(-PrijeKvara), tocke[len(tocke)-1].Kad, citaj)
	if err != nil {
		return nil, err
	}
	kvarovi := Prepoznaj(tocke, s, nizovi)
	for i := range kvarovi {
		kvarovi[i].BaremOd = nedovrseno && kvarovi[i].Od.Equal(tocke[0].Kad)
	}
	return kvarovi, nil
}

// nizoviSusjeda su očitanja susjeda od od do do, s njihovim vlastitim
// kvarovima označenima kao nepoznata (BezKvarova).
func (p *Procjenitelj) nizoviSusjeda(ctx context.Context, susjedi []Susjed, od, do time.Time, citaj citacOcitanja) (map[string][]Tocka, error) {
	nizovi := map[string][]Tocka{}
	for _, n := range susjedi {
		niz, err := citaj(ctx, n.Letva, od, do)
		if err != nil {
			return nil, err
		}
		nizovi[n.Letva] = BezKvarova(niz, p.Vlastita(ctx, n.Letva))
	}
	return nizovi, nil
}

// sPocetkom su točke s dodanim starijim očitanjima letve, po ProzorStanja
// unatrag, dok prva točka leži u mogućem kvaru (nejasanPocetak), a najviše
// NajdaljeUnatrag prije zadnje. Bez toga kvar dulji od prozora (Siga 30
// dana) počinje prvom točkom, trajanje mu stane na dva tjedna, a kad se
// susjed u tom prozoru pomakne manje od praga, okvir nestane dok uređaj i
// dalje stoji. nedovrseno je true kad se stalo na NajdaljeUnatrag, a prva
// točka je još u mogućem kvaru.
func (p *Procjenitelj) sPocetkom(ctx context.Context, sifra string, tocke []Tocka, s Svojstva) ([]Tocka, bool, error) {
	granica := tocke[len(tocke)-1].Kad.Add(-NajdaljeUnatrag)
	for nejasanPocetak(tocke, s) {
		prva := tocke[0].Kad
		if !prva.After(granica) {
			return tocke, true, nil
		}
		od := prva.Add(-ProzorStanja)
		if od.Before(granica) {
			od = granica
		}
		ranije, err := p.Ocitanja(ctx, sifra, od, prva.Add(-time.Second))
		if err != nil {
			return nil, false, err
		}
		// Očitanje do pola sata prije prve točke svede se na njezin sat.
		ranije = slices.DeleteFunc(ranije, func(x Tocka) bool { return !x.Kad.Before(prva) })
		if len(ranije) == 0 {
			return tocke, false, nil
		}
		tocke = slices.Concat(ranije, tocke)
		if od.Equal(granica) {
			return tocke, nejasanPocetak(tocke, s), nil
		}
	}
	return tocke, false, nil
}

// nejasanPocetak javlja leži li prva točka u mogućem kvaru kojem se početak
// ne vidi: u nizu iste vrijednosti od barem NajkraceTrajanje ili daleko
// izvan raspona.
func nejasanPocetak(t []Tocka, s Svojstva) bool {
	return t[krajNiza(t, 0)].Kad.Sub(t[0].Kad) >= NajkraceTrajanje || s.Raspon.Daleko(t[0].Cm)
}

// Stanje je kvar mjerila koji traje na letvi (zadnje automatsko očitanje u
// zadnja dva tjedna je u kvaru, ili je uređaj označen kao pokvaren), ili
// nil. Izračunato se pamti StanjeVrijedi, dok se oznake kvara letve ne
// promijene: oznaka stavljena, zatvorena ili obrisana na drugom računalu
// stigne razmjenom i Zaboravi za nju nitko ne zove. Dok svojstva
// letve nisu naučena (učenje iz arhive traje oko sekunde po letvi), stranica
// ne čeka: stanje je samo ručna oznaka, a učenje ide u pozadini.
// Ide istim putem kao Stanja, za jednu šifru.
func (p *Procjenitelj) Stanje(ctx context.Context, sifra string) (*Kvar, error) {
	var traje *Kvar
	if err := p.Stanja(ctx, []string{sifra}, func(_ string, k *Kvar) { traje = k }); err != nil {
		return nil, err
	}
	return traje, nil
}

// UcenjeZaDokument je koliko dokument najviše čeka učenje svojstava letve
// iz arhive. Na kopiji arhive 23. 12. 2026. učenje je trajalo 0,1 do 0,2 s
// po letvi, a provjera naučene letve 1 do 3 ms. Dulje učenje ide dalje u
// pozadini, a dokument kaže da kvar nije provjeren.
const UcenjeZaDokument = 3 * time.Second

// ErrNijeNauceno: svojstva letve nisu naučena, pa se kvar ne da provjeriti.
var ErrNijeNauceno = errors.New("svojstva letve još nisu naučena")

// KvaroviRazdoblja su automatski prepoznati kvarovi letve u očitanjima od
// od do do, za akt, izvješće i list dnevnika: i kvar koji je prestao i kvar
// koji je prekinula ili zamijenila ručna oznaka. Ručne oznake nisu među
// njima. Početak kvara traži se kao u Kvarovi, od ProzorStanja prije od, a
// razdoblje je najviše NajdaljeUnatrag. Nenaučena svojstva letve uče se
// odmah, a kad to ne uspije ni u UcenjeZaDokument, vraća se ErrNijeNauceno.
// Računalo koje arhivu nema ne prepoznaje kvar, kao ni Stanje: tada je
// popis prazan, bez greške. Ništa se ne pamti.
func (p *Procjenitelj) KvaroviRazdoblja(ctx context.Context, sifra string, od, do time.Time) ([]Kvar, error) {
	if err := p.naucenaZaDokument(ctx, sifra); err != nil {
		if bezArhive(err) {
			return nil, nil
		}
		return nil, fmt.Errorf("%w: %w", ErrNijeNauceno, err)
	}
	if do.Sub(od) > NajdaljeUnatrag {
		od = do.Add(-NajdaljeUnatrag)
	}
	tocke, err := p.Ocitanja(ctx, sifra, od.Add(-ProzorStanja), do)
	if err != nil {
		return nil, err
	}
	return p.automatski(ctx, sifra, tocke, p.Svojstva, p.Ocitanja)
}

// naucenaZaDokument uči svojstva letve ako još nisu naučena i čeka najviše
// UcenjeZaDokument; učenje koje traje dulje završi u pozadini.
func (p *Procjenitelj) naucenaZaDokument(ctx context.Context, sifra string) error {
	if _, ima := p.zapamcena(p.svojstva, sifra); ima {
		return nil
	}
	gotovo := make(chan error, 1)
	go func() {
		p.uciMu.Lock()
		defer p.uciMu.Unlock()
		if _, ima := p.zapamcena(p.svojstva, sifra); ima {
			gotovo <- nil
			return
		}
		_, ucenje, err := p.uciSvojstva(context.WithoutCancel(ctx), sifra)
		gotovo <- cmp.Or(err, ucenje)
	}()
	select {
	case err := <-gotovo:
		return err
	case <-time.After(p.ucenjeZaDokument):
		return fmt.Errorf("učenje traje dulje od %s", p.ucenjeZaDokument)
	case <-ctx.Done():
		return ctx.Err()
	}
}

// bezArhive javlja da se datoteka arhive ne da otvoriti jer je nema
// (SQLite: unable to open database file). Pokvarena arhiva ili arhiva bez
// tablice nisu to.
func bezArhive(err error) bool {
	var s interface{ Code() int }
	return errors.As(err, &s) && s.Code()&0xff == 14
}

// Zaboravi briše zapamćeno stanje letve, da se nova ručna oznaka vidi
// odmah, a ne tek kad prođe StanjeVrijedi.
func (p *Procjenitelj) Zaboravi(sifra string) {
	p.mu.Lock()
	defer p.mu.Unlock()
	delete(p.stanja, sifra)
}

// BezCekanja prepoznaje kvarove kao Procjenitelj, ali ne čeka učenje iz
// arhive, za stranice: dok svojstva letve nisu naučena, kvarovi su samo
// ručne oznake, a učenje ide u pozadini (kao Stanje).
type BezCekanja struct{ P *Procjenitelj }

// Naucena javlja jesu li svojstva letve naučena. Kad nisu, počne ih učiti u
// pozadini, a Kvarovi su dotad samo ručne oznake.
func (b BezCekanja) Naucena(sifra string) bool {
	_, ima := b.P.zapamcena(b.P.svojstva, sifra)
	if !ima {
		b.P.uciUPozadini(sifra)
	}
	return ima
}

// Kvarovi su Procjenitelj.Kvarovi letve čija su svojstva već naučena.
func (b BezCekanja) Kvarovi(ctx context.Context, sifra string, tocke []Tocka) ([]Kvar, error) {
	if !b.Naucena(sifra) {
		oznake, err := b.P.oznake(ctx, sifra)
		if err != nil {
			return nil, err
		}
		return sOznakama(nil, oznake, tocke, b.P.sada()), nil
	}
	return b.P.Kvarovi(ctx, sifra, tocke)
}

// uciUPozadini uči svojstva letve u pozadini, jednom u isto vrijeme.
func (p *Procjenitelj) uciUPozadini(sifra string) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.uci[sifra] {
		return
	}
	p.uci[sifra] = true
	go func() {
		defer func() {
			p.mu.Lock()
			delete(p.uci, sifra)
			p.mu.Unlock()
		}()
		if _, err := p.Svojstva(context.Background(), sifra); err != nil {
			log.Printf("kvar mjerila %s: svojstva se ne daju naučiti: %v", sifra, err)
		}
	}()
}

// Pripremi uči svojstva svih letvi s automatskim očitanjima, jednu po
// jednu, da stranica i prognoza ne čekaju arhivu. Zove se u pozadini pri
// pokretanju.
func (p *Procjenitelj) Pripremi(ctx context.Context) error {
	sifre, err := automatskeLetve(ctx, p.ocitanja)
	if err != nil {
		return fmt.Errorf("letve s automatskim očitanjima: %w", err)
	}
	for _, s := range sifre {
		if _, err := p.Svojstva(ctx, s); err != nil || ctx.Err() != nil {
			return cmp.Or(err, ctx.Err())
		}
	}
	return nil
}

// automatskeLetve su šifre letvi koje imaju automatska očitanja vodostaja.
// Prve su letve s otvorenom oznakom kvara: naslovna i popis letava čekaju
// da se nauče, jer im stadij daje zadnje dobro očitanje prije kvara.
func automatskeLetve(ctx context.Context, baza *sql.DB) ([]string, error) {
	rows, err := baza.QueryContext(ctx, `SELECT s.code FROM stations s
		WHERE EXISTS (SELECT 1 FROM readings o WHERE o.station_id = s.id AND o.level_cm IS NOT NULL AND o.source <> '`+models.ReadingSourceManual+`')
		ORDER BY EXISTS (SELECT 1 FROM kvarovi_uredjaja k WHERE k.letva = s.code AND k.do_ IS NULL) DESC, s.code`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []string
	for rows.Next() {
		var s string
		if err := rows.Scan(&s); err != nil {
			return nil, err
		}
		out = append(out, s)
	}
	return out, rows.Err()
}

// kvarKojiTraje je kvar koji traje i koji se pokazuje na stranici i u
// pomoćniku. Prednost ima ručna oznaka, i to najranija (dvije otvorene
// oznake iste letve nastanu s dva računala). Zatim kvar čije sate prognoza
// ne uzima: u odskoku koji susjed ne potvrđuje može trajati i zaglavljen
// kvar koji potvrđuje (bezObuhvacenih), a okvir mora reći da prognoza te
// sate ne uzima. Inače zadnji kvar koji traje.
func kvarKojiTraje(kvarovi []Kvar) *Kvar {
	var oznacen, bez, zadnji *Kvar
	for i := range kvarovi {
		k := &kvarovi[i]
		if !k.Traje {
			continue
		}
		zadnji = k
		if k.BezPrognoze() {
			bez = k
		}
		if oznacen == nil && k.Oznaka != nil {
			oznacen = k
		}
	}
	return cmp.Or(oznacen, bez, zadnji)
}

// satTocke je puni sat kojem očitanje iz trenutka t pripada: najbliži, a na
// pola sata kasniji.
func satTocke(t time.Time) time.Time { return t.Add(30 * time.Minute).Truncate(time.Hour) }

// PoSatu svodi očitanja (po vremenu) na pune sate kao prognoza: svaki puni
// sat uzima očitanje najbliže sebi, najviše pola sata prije ili poslije, a
// od dva jednako udaljena ranije.
func PoSatu(t []Tocka) []Tocka {
	po := map[int64]Tocka{}
	for _, x := range t {
		sat := satTocke(x.Kad)
		if prije, ima := po[sat.Unix()]; ima && udaljenost(prije.Kad, sat) <= udaljenost(x.Kad, sat) {
			continue
		}
		po[sat.Unix()] = x
	}
	sati := slices.Sorted(maps.Keys(po))
	out := make([]Tocka, len(sati))
	for i, s := range sati {
		out[i] = Tocka{Kad: time.Unix(s, 0).UTC(), Cm: po[s].Cm}
	}
	return out
}

func udaljenost(a, b time.Time) time.Duration { return max(a.Sub(b), b.Sub(a)) }

// BezSkokova su točke bez lažnih skokova i onih koje još čekaju potvrdu
// (paket skok).
func BezSkokova(t []Tocka, prag float64) []Tocka {
	st := make([]skok.Tocka, len(t))
	for i, x := range t {
		st[i] = skok.Tocka{Kad: x.Kad, Cm: x.Cm}
	}
	out := make([]Tocka, 0, len(t))
	for i, o := range skok.Procijeni(st, prag) {
		if o == skok.Prihvaceno {
			out = append(out, t[i])
		}
	}
	return out
}

// Izuzeta javlja je li letva takva da njezin kvar ne prepoznajemo
// (Stanica.Izuzeta); kad se registar ne da pročitati, nije.
func (p *Procjenitelj) Izuzeta(ctx context.Context, sifra string) bool {
	st, err := p.stanica(ctx, sifra)
	return err == nil && st.Izuzeta()
}
