package web

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"gocop/internal/hydro"
	"gocop/internal/models"
)

// provjeraBrojeva skuplja polja obrasca koja su popunjena, a ne daju se
// pročitati kao broj. Takav obrazac se ne sprema: inače bi se pročitala kao
// prazna i obrisala ono što je bilo upisano.
type provjeraBrojeva struct {
	krivo []string
	// necitljivi su popisi iz obrasca koji nisu stigli cijeli (retci)
	necitljivi []string
	// imaNepotpunih: među krivima je i redak kojem nešto nedostaje
	imaNepotpunih bool
}

func (p *provjeraBrojeva) dodaj(polje, upisano, zasto string) {
	p.krivo = append(p.krivo, fmt.Sprintf("u polju „%s” piše „%s”, %s", polje, strings.TrimSpace(upisano), zasto))
}

// nepotpun javlja redak popisa kojem nešto nedostaje, jer bi spremanjem
// nestao. red je oznaka retka iz retci, a ostalo što je u njemu upisano;
// potpuno prazan redak smije otpasti.
func (p *provjeraBrojeva) nepotpun(red, sto string, ostalo ...string) {
	if strings.TrimSpace(strings.Join(ostalo, "")) != "" {
		p.krivo = append(p.krivo, strings.TrimSuffix(red, ", ")+": "+sto)
		p.imaNepotpunih = true
	}
}

// broj provjerava polje koje čita parseBroj
func (p *provjeraBrojeva) broj(polje, upisano string) {
	if strings.TrimSpace(upisano) == "" {
		return
	}
	if _, ok := parseBroj(upisano); !ok {
		p.dodaj(polje, upisano, "a to nije broj")
	}
}

// cijeli provjerava polje koje čita atoi
func (p *provjeraBrojeva) cijeli(polje, upisano string) {
	if strings.TrimSpace(upisano) == "" {
		return
	}
	v, ok := parseBroj(upisano)
	if n := atoi(upisano); !ok && n == 0 || ok && v != float64(int(v)) && n == int(v) {
		p.dodaj(polje, upisano, "a treba cijeli broj")
	}
}

// centimetri provjerava polje koje čita centimetriIzUnosa
func (p *provjeraBrojeva) centimetri(polje, upisano string) {
	if strings.TrimSpace(upisano) == "" || centimetriIzUnosa(upisano) != nil {
		return
	}
	p.dodaj(polje, upisano, "a treba cijeli broj centimetara, npr. 350")
}

// reMetriNadMorem prepoznaje kotu upisanu u polje praga: „206,30 m n. m.”,
// „206,30 mnm”, „206,30 m”
var reMetriNadMorem = regexp.MustCompile(`(?i)[0-9]\s*m(\s*\.?\s*n|\s*$)`)

// prag provjerava prag obrane. Prag koji je već tako zapisan, npr. uputa iz
// Plana, ostaje dok ga nitko ne promijeni.
func (p *provjeraBrojeva) prag(polje, upisano string, spremljeno models.Threshold) {
	upisano = strings.TrimSpace(upisano)
	switch {
	case upisano == "" || centimetriIzUnosa(upisano) != nil || spremljeno.Cm == nil && upisano == strings.TrimSpace(spremljeno.Raw):
	case spremljeno.Cm != nil && pocinjeBrojem(upisano, *spremljeno.Cm):
	case reMetriNadMorem.MatchString(upisano):
		p.dodaj(polje, upisano, "a to su metri nad morem. Prag se uspoređuje s vodostajem na letvi, pa po koti nema stadija obrane: upiši prag u centimetrima na letvi, npr. 350")
	default:
		p.dodaj(polje, upisano, "a prag je cijeli broj centimetara na letvi, npr. 350")
	}
}

// stacionaza provjerava polje ili tekst s kilometrom koji čita hydro. Zapis
// koji je već spremljen ostaje dok ga nitko ne promijeni.
func (p *provjeraBrojeva) stacionaza(polje, upisano, spremljeno string) {
	if strings.TrimSpace(upisano) == strings.TrimSpace(spremljeno) {
		return
	}
	if tisuce, decimalno, da := hydro.DvosmislenKm(upisano); da {
		p.dodaj(polje, upisano, "a ne zna se je li to „"+decimalno+"” ili „"+tisuce+"”. Upiši kilometar na jedan od ta dva načina")
	}
}

// greska je poruka zašto obrazac nije spremljen; nil kad su sva polja u redu.
// sto je početak poruke, npr. „Letva nije spremljena”.
func (p *provjeraBrojeva) greska(sto string) error {
	if len(p.necitljivi) > 0 {
		return errors.New(sto + " jer popis " + strings.Join(p.necitljivi, " ni ") + " nije stigao cijeli. Ništa nije promijenjeno. Osvježi stranicu i upiši izmjene ponovno.")
	}
	switch {
	case len(p.krivo) == 0:
		return nil
	case p.imaNepotpunih:
		return errors.New(sto + ": " + strings.Join(p.krivo, "; ") + ". Ispravi to pa spremi ponovno.")
	case len(p.krivo) == 1:
		return errors.New(sto + ": " + p.krivo[0] + ". Ispravi to polje i spremi ponovno.")
	}
	return errors.New(sto + ": " + strings.Join(p.krivo, "; ") + ". Ispravi ta polja i spremi ponovno.")
}

// centimetriIzUnosa čita vodostaj u cijelim centimetrima: „350”, „+350”,
// „350 cm”; nil kad to nije
func centimetriIzUnosa(s string) *int {
	s = strings.Join(strings.Fields(strings.ReplaceAll(s, "−", "-")), "")
	if len(s) > 2 && strings.EqualFold(s[len(s)-2:], "cm") {
		s = s[:len(s)-2]
	}
	n, err := strconv.Atoi(strings.TrimPrefix(s, "+"))
	if err != nil {
		return nil
	}
	return &n
}

// errStranicaNijeUcitana: skrivena polja s popisima puni skripta stranice, i
// kad je popis prazan ([]). Prazno polje zato znači da skripta nije radila, a
// spremanje bi obrisalo popise.
var errStranicaNijeUcitana = errors.New("Ništa nije spremljeno jer se stranica nije učitala do kraja. Pričekaj da se učita i spremi ponovno")

// prazanPopis javlja da je u obrascu stranice polje nekog od popisa poslano
// prazno
func prazanPopis(forma url.Values, popisi ...string) bool {
	return slices.ContainsFunc(popisi, func(ime string) bool { return forma.Has(ime) && bezTeksta(forma.Get(ime)) })
}

// provjeriBrojeve javlja koja su polja letve popunjena, a nisu broj. stara je
// letva kakva je spremljena, nil za novu.
func (f stationForm) provjeriBrojeve(stara *models.Station) error {
	if f.nijeUcitana {
		return errStranicaNijeUcitana
	}
	p := &provjeraBrojeva{}
	if f.Obrazac == obrazacHistorijat {
		f.provjeriHistorijat(p)
		return p.greska("Historijat letve nije spremljen")
	}
	if stara == nil {
		stara = &models.Station{}
		// nova letva iz jednog zahtjeva nosi i historijat
		f.provjeriHistorijat(p)
	}
	p.stacionaza("Stacionaža", f.Stationing, stara.Stationing)
	p.prag("Pripremno stanje (P)", f.Prep, stara.Prep)
	p.prag("Redovna obrana (R)", f.Regular, stara.Regular)
	p.prag("Izvanredna obrana (I)", f.Emergency, stara.Emergency)
	p.prag("Izvanredno stanje (IS)", f.State, stara.State)
	p.broj("Kota „0”, HVRS71", f.ZeroDatumNew)
	p.broj("Kota „0”, Trst", f.ZeroDatum)
	p.broj("Kota „0”, Baltička", f.ZeroDatumBaltic)
	retci(p, "Zabilježeni ekstremi", f.Extremes, p.ekstrem)
	p.broj("Geografska širina", f.Latitude)
	p.broj("Geografska dužina", f.Longitude)
	if f.UmjerenjeOdsjecak != nil {
		p.broj("Umjerenje, odsječak", *f.UmjerenjeOdsjecak)
	}
	if f.UmjerenjeNagib != nil {
		p.broj("Umjerenje, nagib", *f.UmjerenjeNagib)
	}
	return p.greska("Letva nije spremljena")
}

func (f stationForm) provjeriHistorijat(p *provjeraBrojeva) {
	retci(p, "Povratni vodostaji", f.ReturnLevels, p.povratni)
	retci(p, "Promjene kote nule", f.ZeroDatumHistory, func(red string, r redakPromjeneKote) {
		p.broj(red+"Kota „0”", r.Datum)
		if bezTeksta(r.ValidFrom) && bezTeksta(r.Datum) {
			p.nepotpun(red, "upiši barem „Vrijedi od” ili „Kota „0” (m)”, ili ukloni redak", r.Note)
		}
	})
	retci(p, "Ograde uz nizove", f.OgradeNiza, func(red string, r models.OgradaNiza) {
		ostalo := r.Izvor + r.Velicina + r.Od + r.Do + r.Tekst
		if r.Ispod != nil || r.Iznad != nil {
			ostalo += "granica"
		}
		switch {
		case bezTeksta(r.Izvor):
			p.nepotpun(red, "nije upisan „Izvor”", ostalo)
		case bezTeksta(r.Tekst):
			p.nepotpun(red, "nije upisano „Što treba znati”", ostalo)
		}
	})
}

func bezTeksta(s string) bool { return strings.TrimSpace(s) == "" }

// ekstrem provjerava redak koji čita parseExtremes
func (p *provjeraBrojeva) ekstrem(red string, r redakEkstrema) {
	p.centimetri(red+"Vodostaj", r.LevelCm)
	if bezTeksta(r.LevelCm) && bezTeksta(r.OnDate) {
		p.nepotpun(red, "upiši barem „Vodostaj (cm)” ili „Datum”, ili ukloni redak", r.Source, r.Method, r.Note)
	}
}

// povratni provjerava redak koji čita parseReturnLevels. Granice pouzdanosti
// idu u paru: jedna sama tvrdila bi interval koji nije izračunat.
func (p *provjeraBrojeva) povratni(red string, r redakPovratnog) {
	if god := strings.TrimSpace(r.Years); god == "" {
		p.nepotpun(red, "nije upisano „Jednom u (god.)”", r.LevelCm, r.LowCm, r.HighCm, r.Method, r.Series, r.Source, r.Note, r.ComputedOn)
	} else if n, err := strconv.Atoi(god); err != nil || n <= 0 {
		p.dodaj(red+"Jednom u (god.)", god, "a treba cijeli broj godina, npr. 100")
	}
	p.centimetri(red+"Vodostaj", r.LevelCm)
	p.centimetri(red+"Donja", r.LowCm)
	p.centimetri(red+"Gornja", r.HighCm)
	switch {
	case bezTeksta(r.Years):
	case bezTeksta(r.LowCm) && centimetriIzUnosa(r.HighCm) != nil:
		p.nepotpun(red, "upisana je samo gornja granica, a treba i donja ili nijedna", r.HighCm)
	case bezTeksta(r.HighCm) && centimetriIzUnosa(r.LowCm) != nil:
		p.nepotpun(red, "upisana je samo donja granica, a treba i gornja ili nijedna", r.LowCm)
	}
}

// retci prolazi redove popisa koje obrazac šalje kao JSON. Popis koji se ne da
// pročitati nije prazan popis: spremanje bi obrisalo sve što u njemu stoji.
func retci[T any](p *provjeraBrojeva, popis, raw string, red func(red string, r T)) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return
	}
	var in []T
	if err := json.Unmarshal([]byte(raw), &in); err != nil {
		p.necitljivi = append(p.necitljivi, "„"+popis+"”")
		return
	}
	for i, r := range in {
		red(fmt.Sprintf("%s, %d. redak, ", popis, i+1), r)
	}
}
