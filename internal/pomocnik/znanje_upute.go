package pomocnik

import (
	"context"
	"database/sql"
	"errors"
	"strconv"
	"strings"
	"unicode"
)

// Upute (sjemenke) se u kazalu dijele po odjeljcima ##, kao Pomoć po h4
// (plan „Kraći rezultati alata”, PR 1): pogodak je odjeljak upute, ne
// cijela uputa. Poveznica odjeljka je uputa:ime#odjeljak, a read_help je
// čita kao i Pomoć.

// PrefiksUpute je početak poveznice na uputu (sjemenku)
const PrefiksUpute = "uputa:"

// ErrNemaUpute: nema upute (ili njezina odjeljka) po toj poveznici
var ErrNemaUpute error = &GreskaUpita{Poruka: "Nema upute po toj poveznici. Pozovi search_knowledge s riječima pitanja i uzmi poveznicu iz rezultata; poveznicu ne sastavljaj sam."}

// OdjeljakUpute je jedan odjeljak ## upute: sidro (prazno za uputu bez
// odjeljaka), naslov upute s naslovom odjeljka i tekst bez naslova
type OdjeljakUpute struct {
	Sidro, Naslov, Tekst string
}

// sidroUvoda je sidro teksta upute prije prvog odjeljka ##
const sidroUvoda = "uvod"

// OdjeljciUpute dijeli uputu po recima koji počinju s „## ”. Tekst prije
// prvog odjeljka je odjeljak „uvod”; uputa bez ## je jedan odjeljak bez
// sidra. Isto sidro drugi put dobiva broj (-2, -3…).
func OdjeljciUpute(s Sjemenka) []OdjeljakUpute {
	var out []OdjeljakUpute
	vidjeno := map[string]int{}
	trenutni := OdjeljakUpute{Naslov: s.Naslov}
	var tekst []string
	zatvori := func() {
		trenutni.Tekst = strings.TrimSpace(strings.Join(tekst, "\n"))
		if trenutni.Tekst != "" {
			out = append(out, trenutni)
		}
	}
	for _, redak := range strings.Split(s.Tekst, "\n") {
		naslov, ok := strings.CutPrefix(redak, "## ")
		if !ok {
			tekst = append(tekst, redak)
			continue
		}
		zatvori()
		naslov = strings.TrimSpace(naslov)
		trenutni = OdjeljakUpute{Sidro: jedinstvenoSidro(vidjeno, sidroIzNaslova(naslov)), Naslov: s.Naslov + " — " + naslov}
		tekst = nil
	}
	zatvori()
	if len(out) > 1 || (len(out) == 1 && out[0].Sidro != "") {
		for i := range out {
			if out[i].Sidro == "" {
				out[i].Sidro = sidroUvoda
			}
		}
	}
	return out
}

// jedinstvenoSidro dodaje broj sidru koje se već pojavilo u uputi
func jedinstvenoSidro(vidjeno map[string]int, sidro string) string {
	vidjeno[sidro]++
	if n := vidjeno[sidro]; n > 1 {
		return sidro + "-" + strconv.Itoa(n)
	}
	return sidro
}

// hrvatskaSlova se u sidru pišu bez kvačica
var hrvatskaSlova = strings.NewReplacer("č", "c", "ć", "c", "đ", "d", "š", "s", "ž", "z")

// sidroIzNaslova: „Kojim alatom?” → kojim-alatom; naslov bez slova je
// „odjeljak”
func sidroIzNaslova(naslov string) string {
	var b strings.Builder
	crtica := false
	for _, r := range hrvatskaSlova.Replace(strings.ToLower(naslov)) {
		if r < unicode.MaxASCII && (unicode.IsLetter(r) || unicode.IsDigit(r)) {
			if crtica && b.Len() > 0 {
				b.WriteByte('-')
			}
			b.WriteRune(r)
			crtica = false
			continue
		}
		crtica = true
	}
	if b.Len() == 0 {
		return "odjeljak"
	}
	return b.String()
}

// poveznicaUpute je uputa:ime#sidro, a bez sidra uputa:ime
func poveznicaUpute(ime, sidro string) string {
	if sidro == "" {
		return PrefiksUpute + ime
	}
	return PrefiksUpute + ime + "#" + sidro
}

// upisiUputeUKazalo upisuje odjeljke svih uputa u kazalo; alati i kada
// upute idu samo uz prvi odjeljak, da ne podignu svaki odjeljak iste upute
func upisiUputeUKazalo(ctx context.Context, tx *sql.Tx) error {
	rows, err := tx.QueryContext(ctx, `SELECT vrsta, ime, naslov, alati, kada, tekst FROM sjemenke ORDER BY vrsta, ime`)
	if err != nil {
		return err
	}
	var upute []ZapisSjemenke
	for rows.Next() {
		var s ZapisSjemenke
		var alati string
		if err := rows.Scan(&s.Vrsta, &s.Ime, &s.Naslov, &alati, &s.Kada, &s.Tekst); err != nil {
			return errors.Join(err, rows.Close())
		}
		s.Alati = popisAlata(alati)
		upute = append(upute, s)
	}
	if err := errors.Join(rows.Err(), rows.Close()); err != nil {
		return err
	}
	for _, s := range upute {
		if err := upisiOdjeljkeUpute(ctx, tx, s); err != nil {
			return err
		}
	}
	return nil
}

// upisiOdjeljkeUpute upisuje odjeljke jedne upute u kazalo
func upisiOdjeljkeUpute(ctx context.Context, tx *sql.Tx, s ZapisSjemenke) error {
	alati, kada := strings.Join(s.Alati, ", "), s.Kada
	for _, o := range OdjeljciUpute(s.Sjemenka) {
		if _, err := tx.ExecContext(ctx, `INSERT INTO kazalo (naslov, alati, kada, tekst, vrsta, kljuc, poveznica)
			VALUES (?, ?, ?, ?, ?, ?, ?)`, o.Naslov, alati, kada, o.Tekst, s.Vrsta, s.Ime, poveznicaUpute(s.Ime, o.Sidro)); err != nil {
			return err
		}
		alati, kada = "", ""
	}
	return nil
}

// Uputa čita uputu po poveznici uputa:ime (cijela, po odjeljcima) ili
// uputa:ime#sidro (jedan odjeljak). Kad ugrađena i administratorova uputa
// imaju isto ime, vrijedi administratorova: to su pravila čvora.
func (z *Znanje) Uputa(ctx context.Context, poveznica string) (PoglavljePomoci, error) {
	ime, sidro, _ := strings.Cut(strings.TrimPrefix(strings.TrimSpace(poveznica), PrefiksUpute), "#")
	ime, sidro = strings.TrimSpace(ime), strings.TrimSpace(sidro)
	var s Sjemenka
	err := z.db.QueryRowContext(ctx, `SELECT ime, naslov, tekst FROM sjemenke WHERE ime = ?
		ORDER BY vrsta = ? DESC LIMIT 1`, ime, VrstaAdministrator).Scan(&s.Ime, &s.Naslov, &s.Tekst)
	if errors.Is(err, sql.ErrNoRows) {
		return PoglavljePomoci{}, ErrNemaUpute
	}
	if err != nil {
		return PoglavljePomoci{}, err
	}
	cijela := poveznicaUpute(s.Ime, "")
	p := PoglavljePomoci{Sidro: cijela, Poglavlje: cijela, Naslov: s.Naslov}
	for _, o := range OdjeljciUpute(s) {
		if sidro == "" || o.Sidro == sidro {
			p.Dijelovi = append(p.Dijelovi, DioPomoci{Sidro: poveznicaUpute(s.Ime, o.Sidro), Naslov: o.Naslov, Tekst: o.Tekst})
		}
	}
	if len(p.Dijelovi) == 0 {
		return PoglavljePomoci{}, ErrNemaUpute
	}
	if sidro != "" {
		p.Sidro, p.Naslov = p.Dijelovi[0].Sidro, p.Dijelovi[0].Naslov
	}
	return p, nil
}
