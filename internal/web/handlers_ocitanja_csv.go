package web

import (
	"bytes"
	"cmp"
	"context"
	"crypto/sha256"
	"encoding/csv"
	"encoding/hex"
	"errors"
	"fmt"
	"log"
	"math"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/google/uuid"
	"gocop/internal/models"
	"gocop/internal/repository"
	"gocop/internal/service"
	"golang.org/x/text/encoding/charmap"
)

// Izvoz i ispravak operativnih očitanja preko CSV-a.
//
// Razlika prema arhivi je bitna. Arhiva se ne dira: ispravak stoji uz nju i
// vidi se kao ispravak. Očitanja su živ zapis ovog programa, pa se ispravkom
// stvarno mijenjaju — kroz istu knjigu verzija kao izmjena jednog po jednog,
// tako da se poslije zna tko je i kad što promijenio.
//
// Zato ovdje ključ nije vrijeme nego identifikator očitanja: vrijeme je jedna
// od stvari koje se ispravljaju (netko upiše 13 umjesto 07 sati), pa po njemu
// redak ne bi bio prepoznatljiv.

// stupciOcitanja je zaglavlje izvezene datoteke. Prva tri stupca ne diraj —
// oni kažu koji je redak koji; ostali su ono što se ispravlja.
var stupciOcitanja = []string{
	"id", "vrijeme", "vodostaj_cm", "nizvodni_cm", "temperatura_c", "protok_m3s", "ocitao", "napomena", "obrisi", "izvor", "upisao",
	// kiša s kišomjera uz letvu je dodana poslije, pa je na kraju: stupci
	// na koje su navikli ostaju na svom mjestu
	"oborina_mm",
	// kakvoća, vrsta bilješke, kvar uređaja i vrijednost prije ispravka idu
	// na kraj: vraćena datoteka ih ne čita, a starija bez njih i dalje prolazi
	"kakvoca", "vrsta_biljeske", "kvar_uredjaja", "sirovo_cm",
	// ledena pojava i postotak površine pod ledom: na kraju tablice; vraćena
	// datoteka ih čita, a starija bez njih ne dira upisani led
	"led", "led_posto",
}

// decimalaUDatoteku ispisuje decimalni broj za datoteku: decimalni zarez kao
// u Excelu na hrvatskom, bez razdjelnika tisućica da se ne pomiješa s
// decimalnom točkom pri vraćanju
func decimalaUDatoteku(v *float64) string {
	if v == nil {
		return ""
	}
	return strings.Replace(strconv.FormatFloat(*v, 'f', -1, 64), ".", ",", 1)
}

func decimalaIliCrta(v *float64) string {
	if v == nil {
		return ""
	}
	return brojHRf(*v, -1)
}

// letvaIzPutanje čita letvu iz putanje, postaju ili objekt, kako je već
// stranica povijesti pozvana.
func (h *ReadingsHandler) letvaIzPutanje(w http.ResponseWriter, r *http.Request) (*models.Station, *models.Structure, bool) {
	if strings.HasPrefix(r.URL.Path, "/readings/structure/") {
		return h.ucitajLetvu(w, r, "", r.PathValue("id"))
	}
	return h.ucitajLetvu(w, r, r.PathValue("id"), "")
}

// vezaLetve je putanja natrag na stranicu te letve.
func vezaLetve(station *models.Station, structure *models.Structure) string {
	if structure != nil {
		return "/readings/structure/" + structure.ID.String()
	}
	if station != nil {
		return "/readings/station/" + station.ID.String()
	}
	return "/readings"
}

// povratakIspravaka: ispravci očitanja vraćaju se na karticu Uvoz i izvoz
// letve ili objekta (objekt je dobio karticu Odlukama (15. 11. 2026.), 6)
func povratakIspravaka(station *models.Station, structure *models.Structure) string {
	return vezaLetve(station, structure) + "/uvoz-izvoz"
}

// HandleOcitanjaIzvoz šalje očitanja letve kao CSV, za pregled i ispravak.
func (h *ReadingsHandler) HandleOcitanjaIzvoz(w http.ResponseWriter, r *http.Request) {
	station, structure, ok := h.letvaIzPutanje(w, r)
	if !ok {
		return
	}
	f := repository.ReadingFilter{}
	sifra := "letva"
	if structure != nil {
		f.StructureID = structure.ID.String()
		sifra = structure.Code
	} else {
		f.StationID = station.ID.String()
		sifra = station.Code
	}
	sve, err := h.readingService.List(r.Context(), f)
	if err != nil {
		greskaIzvozaOcitanja(w, err)
		return
	}
	// bez oznaka datoteka bi tvrdila da kvara nije bilo
	oznake, procitane := h.oznakeZaIzvoz(r.Context(), station)
	if !procitane {
		http.Error(w, "Datoteka nije složena: oznake kvara mjernog uređaja ne daju se pročitati. Pokušaj ponovno.", http.StatusInternalServerError)
		return
	}
	// Izvozi se ono razdoblje koje je na zaslonu odabrano, da datoteka odgovara
	// onome što se gledalo. Bez odabira ide sve.
	sve = uRazdoblju(sve, r.URL.Query().Get("pogled"))
	// od najstarijeg prema novijem: tako se čita i tako se ispravlja
	for i, j := 0, len(sve)-1; i < j; i, j = i+1, j-1 {
		sve[i], sve[j] = sve[j], sve[i]
	}

	if sifra == "" {
		sifra = "letva"
	}
	ime := fmt.Sprintf("%s_ocitanja_%s.csv", sifra, time.Now().In(models.Zagreb).Format("2006-01-02"))
	w.Header().Set("Content-Type", "text/csv; charset=utf-8")
	w.Header().Set("Content-Disposition", `attachment; filename="`+ime+`"`)
	w.Write([]byte{0xEF, 0xBB, 0xBF}) // BOM, da Excel prepozna hrvatska slova

	cw := csv.NewWriter(w)
	cw.Comma = ';'
	defer cw.Flush()
	_ = cw.Write(stupciOcitanja)
	for _, rd := range sve {
		if err := cw.Write(redakIzvoza(rd, oznake)); err != nil {
			log.Printf("izvoz očitanja %s: %v", sifra, err)
			return
		}
	}
}

// greskaIzvozaOcitanja: datoteka bez starijih očitanja izgledala bi kao da ih
// nije bilo, pa se uz zatvorenu arhivu ne slaže.
func greskaIzvozaOcitanja(w http.ResponseWriter, err error) {
	if errors.Is(err, repository.ErrArhivaZaboravljenih) {
		http.Error(w, "Datoteka nije složena: starija očitanja čuva arhiva vodostaja, a ona sad nije otvorena. Pokušaj ponovno kasnije.", http.StatusServiceUnavailable)
		return
	}
	http.Error(w, err.Error(), http.StatusInternalServerError)
}

// uRazdoblju sužava popis na isti pogled koji stranica pokazuje.
func uRazdoblju(sve []models.Reading, pogled string) []models.Reading {
	if pogled == "" || pogled == "sve" {
		return sve
	}
	n, err := strconv.Atoi(pogled)
	if err != nil {
		return sve
	}
	out := sve[:0:0]
	if n > 1900 { // godina
		for _, rd := range sve {
			if rd.LocalTime().Year() == n {
				out = append(out, rd)
			}
		}
		return out
	}
	if n <= 0 || n > 3650 {
		return sve
	}
	granica := time.Now().AddDate(0, 0, -n)
	for _, rd := range sve {
		if rd.MeasuredAt.After(granica) {
			out = append(out, rd)
		}
	}
	return out
}

func cijeliBroj(v *int) string {
	if v == nil {
		return ""
	}
	return strconv.Itoa(*v)
}

// kvarUredjaja je "da" za očitanje preuzeto s mjernog uređaja u vrijeme kad
// je uređaj po ručnoj oznaci bio u kvaru, istim pravilom kao u prognozi
// (models.KvarUredjaja.PokrivaOcitanje). Ručno očitanje iz istog vremena
// vrijedi, kao i ono koje je program ispravio po ručnom.
func kvarUredjaja(rd models.Reading, oznake []models.KvarUredjaja) string {
	if rd.Source == models.ReadingSourceAutomatic &&
		slices.ContainsFunc(oznake, func(o models.KvarUredjaja) bool { return o.PokrivaOcitanje(rd.MeasuredAt) }) {
		return "da"
	}
	return ""
}

// oznakeZaIzvoz su ručne oznake kvara letve; objekt ih nema. Drugi podatak
// je false kad se ne daju pročitati.
func (h *ReadingsHandler) oznakeZaIzvoz(ctx context.Context, station *models.Station) ([]models.KvarUredjaja, bool) {
	if station == nil || h.repoOznaka() == nil {
		return nil, true
	}
	return h.procitaneOznake(ctx, station)
}

// csvZasticenPocetak javlja počinje li tekst znakom koji Excel čita kao
// formulu ili posebnu naredbu (=, +, -, @, tabulator, novi redak), ili
// nizom jednostrukih navodnika ispred takvog znaka (da povratni uvoz
// razlikuje stvarni navodnik od zaštite koju je stavio izvoz).
func csvZasticenPocetak(s string) bool {
	ost := strings.TrimLeft(s, "'")
	if ost == "" {
		return false
	}
	switch ost[0] {
	case '=', '+', '-', '@', '\t', '\r', '\n':
		return true
	}
	return false
}

// csvSiguran štiti slobodan tekst u CSV izvozu od tumačenja kao Excel
// formule jednostrukim navodnikom na početku.
func csvSiguran(s string) string {
	if csvZasticenPocetak(s) {
		return "'" + s
	}
	return s
}

// csvBezZastite skida jednostruki navodnik koji je dodao csvSiguran i javlja
// je li zaštita bila prisutna; tekst koji stvarno počinje navodnikom ostaje
// nepromijenjen.
func csvBezZastite(s string) (string, bool) {
	if strings.HasPrefix(s, "'") && csvZasticenPocetak(s[1:]) {
		return s[1:], true
	}
	return s, false
}

// poljeTeksta čita tekstualno polje vraćenog CSV-a očitanja: ako nosi zaštitu
// koju je stavio csvSiguran, skida je bez diranja vodećeg tabulatora ili
// novog retka; inače skida suvišne razmake kao i dosad.
func poljeTeksta(r []string, i int) string {
	if i < 0 || i >= len(r) {
		return ""
	}
	if bez, bilo := csvBezZastite(r[i]); bilo {
		return bez
	}
	return strings.TrimSpace(r[i])
}

// redakIzvoza su stupci jednog očitanja, redom kao stupciOcitanja
func redakIzvoza(rd models.Reading, oznake []models.KvarUredjaja) []string {
	return []string{
		rd.ID.String(),
		rd.LocalTime().Format("2006-01-02 15:04"),
		cijeliBroj(rd.LevelCm),
		cijeliBroj(rd.Level2Cm),
		decimalaUDatoteku(rd.TempC),
		decimalaUDatoteku(rd.FlowM3s),
		csvSiguran(rd.Observer),
		csvSiguran(rd.Note),
		"", // ovdje se upisuje "da" za brisanje
		csvSiguran(rd.SourceLabel()),
		csvSiguran(rd.UserName),
		decimalaUDatoteku(rd.RainMm),
		models.QualityLabel(rd.Quality),
		models.NazivVrsteBiljeske(rd.VrstaBiljeske),
		kvarUredjaja(rd, oznake),
		cijeliBroj(rd.SirovoCm),
		ledZaIzvoz(rd.Led),
		cijeliBroj(rd.LedPosto),
	}
}

// ledZaIzvoz piše naziv ledene pojave; nepoznatu vrijednost novijeg programa
// ostavlja kakva je upisana, da je povratak bez izmjena ne dira.
func ledZaIzvoz(led string) string {
	if n := models.NazivLeda(led); n != "" {
		return n
	}
	return led
}

// RedakOcitanja je jedan redak vraćene datoteke: što je bilo, što bi postalo.
type RedakOcitanja struct {
	Redak   int
	ID      uuid.UUID
	Staro   models.Reading
	Novo    models.Reading
	Brisati bool
	Izmjene []Izmjena
	Greska  string
}

// Izmjena je jedno promijenjeno polje, da se u pregledu vidi točno što se mijenja.
type Izmjena struct {
	Polje, Staro, Novo string
}

func (r RedakOcitanja) Mijenja() bool { return r.Greska == "" && (r.Brisati || len(r.Izmjene) > 0) }

// Stanje je otisak zapisa u trenutku pregleda; ako se očitanje promijeni prije
// potvrde, otisak više ne odgovara i redak se preskače.
func (r RedakOcitanja) Stanje() string { return stanjeOcitanja(r.Staro) }

// PoljaIzmjena nabraja polja koja je pregled pokazao kao promijenjena, da
// potvrda ne dira ostala polja zapisa.
func (r RedakOcitanja) PoljaIzmjena() string {
	if r.Brisati || len(r.Izmjene) == 0 {
		return ""
	}
	nazivi := make([]string, len(r.Izmjene))
	for i, iz := range r.Izmjene {
		nazivi[i] = iz.Polje
	}
	return strings.Join(nazivi, ",")
}

func stanjeOcitanja(rd models.Reading) string {
	b := fmt.Appendf(nil, "%s|%s|%s|%s|%s|%s|%s|%s|%q|%q|%q|%q|%q|%q|%q|%q|%q|%s|%q|%q|%s",
		rd.UpdatedAt.UTC().Format(time.RFC3339Nano),
		rd.MeasuredAt.UTC().Format(time.RFC3339Nano),
		cijeliBroj(rd.LevelCm), cijeliBroj(rd.Level2Cm), cijeliBroj(rd.SirovoCm),
		decimalaUDatoteku(rd.TempC), decimalaUDatoteku(rd.FlowM3s), decimalaUDatoteku(rd.RainMm),
		rd.Observer, rd.Note, rd.VrstaBiljeske, rd.Quality, rd.Source,
		rd.FlowMethod, rd.FlowNote, rd.TempNote,
		rd.Led, cijeliBroj(rd.LedPosto), rd.StructureState, rd.Gate, cijeliBroj(rd.GatePct),
	)
	sum := sha256.Sum256(b)
	return hex.EncodeToString(sum[:16])
}

// tekstOcitanja vraća sadržaj datoteke kao UTF-8: datoteka koju je Excel na
// Windowsima spremio u windows-1250 pretvara se, a ispravan UTF-8 ne dira.
func tekstOcitanja(sadrzaj []byte) string {
	sadrzaj = bytes.TrimPrefix(sadrzaj, []byte{0xEF, 0xBB, 0xBF}) // BOM za Excel
	if utf8.Valid(sadrzaj) {
		return string(sadrzaj)
	}
	b, err := charmap.Windows1250.NewDecoder().Bytes(sadrzaj)
	if err != nil {
		return string(sadrzaj)
	}
	return string(b)
}

// citajOcitanja čita vraćenu datoteku i uspoređuje je s onim što je u bazi.
// Ništa se ne upisuje: vraća se popis onoga što bi se promijenilo. Excel zna
// sam prepraviti datum ili odsjeći vodeću nulu, pa je taj pogled jedina obrana
// od tihog prepisivanja.
func citajOcitanja(sadrzaj []byte, postojeca map[uuid.UUID]models.Reading) ([]RedakOcitanja, error) {
	cr := csv.NewReader(strings.NewReader(tekstOcitanja(sadrzaj)))
	cr.Comma = ';'
	cr.FieldsPerRecord = -1
	redci, err := cr.ReadAll()
	if err != nil {
		return nil, fmt.Errorf("datoteka nije čitljiva: %w", err)
	}
	if len(redci) < 2 {
		return nil, fmt.Errorf("datoteka nema nijedan redak s podacima")
	}
	glava := redci[0]
	stupac := func(naziv string) int {
		for i, g := range glava {
			if strings.EqualFold(strings.TrimSpace(g), naziv) {
				return i
			}
		}
		return -1
	}
	iID, iVrijeme := stupac("id"), stupac("vrijeme")
	iVodostaj, iNizvodni := stupac("vodostaj_cm"), stupac("nizvodni_cm")
	iOcitao, iNapomena, iObrisi := stupac("ocitao"), stupac("napomena"), stupac("obrisi")
	// starija datoteka bez ovih stupaca ne dira temperaturu, protok, kišu ni led
	iTemperatura, iProtok, iKisa := stupac("temperatura_c"), stupac("protok_m3s"), stupac("oborina_mm")
	iLed, iLedPosto := stupac("led"), stupac("led_posto")
	if iID < 0 || iVrijeme < 0 || iVodostaj < 0 {
		return nil, fmt.Errorf("datoteci nedostaje stupac „id“, „vrijeme“ ili „vodostaj_cm“ — je li izvezena odavde?")
	}
	polje := func(r []string, i int) string {
		if i < 0 || i >= len(r) {
			return ""
		}
		return strings.TrimSpace(r[i])
	}

	var out []RedakOcitanja
	vidjeno := map[uuid.UUID]bool{}
	for i, r := range redci[1:] {
		sirovID := polje(r, iID)
		if sirovID == "" {
			continue // prazan redak na kraju datoteke
		}
		red := RedakOcitanja{Redak: i + 2}
		id, err := uuid.Parse(sirovID)
		if err != nil {
			red.Greska = "prvi stupac nije identifikator očitanja: " + sirovID
			out = append(out, red)
			continue
		}
		red.ID = id
		staro, ima := postojeca[id]
		if !ima {
			red.Greska = greskaNepoznatogOcitanja
			out = append(out, red)
			continue
		}
		if vidjeno[id] {
			red.Greska = "isto očitanje dolazi dvaput u datoteci"
			out = append(out, red)
			continue
		}
		vidjeno[id] = true
		red.Staro = staro

		if da(polje(r, iObrisi)) {
			red.Brisati = true
			out = append(out, red)
			continue
		}

		novo := staro
		kad, err := vrijemeOcitanja(polje(r, iVrijeme))
		if err != nil {
			red.Greska = err.Error()
			out = append(out, red)
			continue
		}
		novo.MeasuredAt = zadrziIzvornoVrijeme(staro, kad)
		if novo.MeasuredAt.After(time.Now().Add(2 * time.Minute)) {
			red.Greska = "vrijeme je u budućnosti: " + polje(r, iVrijeme)
			out = append(out, red)
			continue
		}
		if v, err := neobavezanCm(polje(r, iVodostaj)); err != nil {
			red.Greska = "vodostaj: " + err.Error()
			out = append(out, red)
			continue
		} else {
			novo.LevelCm = v
		}
		if v, err := neobavezanCm(polje(r, iNizvodni)); err != nil {
			red.Greska = "nizvodni vodostaj: " + err.Error()
			out = append(out, red)
			continue
		} else {
			novo.Level2Cm = v
		}
		if g := dodatnaPoljaIzRetka(&novo, func(i int) string { return polje(r, i) }, iTemperatura, iProtok, iKisa, iLed, iLedPosto); g != "" {
			red.Greska = g
			out = append(out, red)
			continue
		}
		if iOcitao >= 0 {
			novo.Observer = poljeTeksta(r, iOcitao)
		}
		if iNapomena >= 0 {
			novo.Note = poljeTeksta(r, iNapomena)
		}
		if g := greskaPraznogOcitanja(staro, novo); g != "" {
			red.Greska = g
			out = append(out, red)
			continue
		}
		red.Novo = novo
		red.Izmjene = razlike(staro, novo)
		out = append(out, red)
	}
	return out, nil
}

// greskaPraznogOcitanja javlja grešku kad je ispravak iz retka maknuo zadnju
// izmjerenu vrijednost koju je zapis imao, ili zadnju napomenu zapisa bez
// izmjerenih vrijednosti i stanja objekta.
func greskaPraznogOcitanja(staro, novo models.Reading) string {
	if staro.HasAnyValue() && !novo.HasAnyValue() {
		return "očitanje bez vodostaja, temperature i protoka — za brisanje upiši „da“ u stupac obrisi"
	}
	if staro.ImaSadrzaj() && !novo.ImaSadrzaj() {
		return "očitanje bez vrijednosti i napomene — za brisanje upiši „da“ u stupac obrisi"
	}
	return ""
}

// dodatnaPoljaIzRetka čita decimalne veličine i ledenu pojavu iz retka CSV-a.
func dodatnaPoljaIzRetka(novo *models.Reading, vrijednost func(int) string, iTemp, iProtok, iKisa, iLed, iLedPosto int) string {
	if g := decimaleIzRetka(novo, vrijednost, iTemp, iProtok, iKisa); g != "" {
		return g
	}
	return ledIzRetka(novo, vrijednost, iLed, iLedPosto)
}

var ledoviIzCSV = map[string]string{
	models.LedNema: models.LedNema,
	strings.ToLower(models.NazivLeda(models.LedNema)): models.LedNema,
	models.LedFrazil: models.LedFrazil,
	strings.ToLower(models.NazivLeda(models.LedFrazil)): models.LedFrazil,
	models.LedObalni: models.LedObalni,
	strings.ToLower(models.NazivLeda(models.LedObalni)): models.LedObalni,
	models.LedLedohod:    models.LedLedohod,
	models.LedLedostaj:   models.LedLedostaj,
	models.LedNeodredjen: models.LedNeodredjen,
	strings.ToLower(models.NazivLeda(models.LedNeodredjen)): models.LedNeodredjen,
}

func ledIzCSV(s string) (string, bool) {
	kod, ok := ledoviIzCSV[strings.ToLower(strings.TrimSpace(s))]
	return kod, ok
}

// neobavezanPosto čita postotak površine pod ledom (cijeli broj; dopušta "%" i
// Excelovo ",00").
func neobavezanPosto(s string) (*int, error) {
	s = strings.TrimSpace(strings.TrimSuffix(strings.TrimSpace(s), "%"))
	if s == "" {
		return nil, nil
	}
	if z := strings.IndexAny(s, ",."); z >= 0 && strings.TrimRight(s[z+1:], "0") == "" {
		s = s[:z]
	}
	v, err := strconv.Atoi(s)
	if err != nil {
		return nil, fmt.Errorf("postotak leda mora biti cijeli broj: %s", s)
	}
	return &v, nil
}

// ledIzRetka čita stupce led i led_posto kad postoje u datoteci. Starija
// datoteka bez njih ne dira upisani led, a prazna ćelija leda ne briše led.
func ledIzRetka(novo *models.Reading, vrijednost func(int) string, iLed, iLedPosto int) string {
	if iLed < 0 && iLedPosto < 0 {
		return ""
	}
	stariLed, stariPosto := novo.Led, novo.LedPosto
	if g := ucitajVrstuLeda(novo, vrijednost, iLed); g != "" {
		return g
	}
	if g := ucitajPostoLeda(novo, vrijednost, iLedPosto); g != "" {
		return g
	}
	return provjeriIzmjenuLeda(novo, stariLed, stariPosto)
}

func provjeriIzmjenuLeda(novo *models.Reading, stariLed string, stariPosto *int) string {
	if novo.Led == stariLed && istiCm(novo.LedPosto, stariPosto) {
		return ""
	}
	if err := novo.ProvjeriLed(); err != nil {
		return "led: " + err.Error()
	}
	return ""
}

func ucitajVrstuLeda(novo *models.Reading, vrijednost func(int) string, iLed int) string {
	if iLed < 0 {
		return ""
	}
	sirov := vrijednost(iLed)
	if sirov == "" {
		if novo.Led != "" {
			return "led se ne briše praznom ćelijom — obriši ga na stranici očitanja"
		}
		return ""
	}
	if sirov == ledZaIzvoz(novo.Led) {
		return ""
	}
	kod, ok := ledIzCSV(sirov)
	if !ok {
		return fmt.Sprintf("led: nepoznata ledena pojava %q", sirov)
	}
	novo.Led = kod
	return ""
}

func ucitajPostoLeda(novo *models.Reading, vrijednost func(int) string, iLedPosto int) string {
	if iLedPosto < 0 {
		if novo.Led != models.LedLedohod {
			novo.LedPosto = nil
		}
		return ""
	}
	v, err := neobavezanPosto(vrijednost(iLedPosto))
	if err != nil {
		return "led: " + err.Error()
	}
	novo.LedPosto = v
	return ""
}

// decimaleIzRetka čita temperaturu, protok i kišu iz retka datoteke; stupac
// kojeg u datoteci nema (indeks < 0) vrijednost ne dira. Vraća grešku retka,
// prazno kad je sve čitljivo.
func decimaleIzRetka(novo *models.Reading, vrijednost func(int) string, iTemperatura, iProtok, iKisa int) string {
	for _, s := range []struct {
		naziv string
		i     int
		v     **float64
	}{{"temperatura", iTemperatura, &novo.TempC}, {"protok", iProtok, &novo.FlowM3s}, {"oborina", iKisa, &novo.RainMm}} {
		if s.i < 0 {
			continue
		}
		v, err := decimalaIzObrasca(vrijednost(s.i))
		if err != nil {
			return s.naziv + ": " + err.Error()
		}
		*s.v = v
	}
	return ""
}

// razlike su polja koja se stvarno mijenjaju. Redak koji ništa ne mijenja ne
// treba ni pokazivati ni upisivati — inače bi svako vraćanje datoteke izgledalo
// kao izmjena svih očitanja.
func razlike(staro, novo models.Reading) []Izmjena {
	var out []Izmjena
	if !staro.MeasuredAt.Equal(novo.MeasuredAt) {
		out = append(out, Izmjena{"vrijeme",
			staro.LocalTime().Format("2.1.2006. 15:04"), novo.LocalTime().Format("2.1.2006. 15:04")})
	}
	if !istiCm(staro.LevelCm, novo.LevelCm) {
		out = append(out, Izmjena{"vodostaj", tekstIliCrta(staro.VodostajTekst()), tekstIliCrta(novo.VodostajTekst())})
	}
	if !istiCm(staro.Level2Cm, novo.Level2Cm) {
		out = append(out, Izmjena{"nizvodni", tekstIliCrta(staro.Vodostaj2Tekst()), tekstIliCrta(novo.Vodostaj2Tekst())})
	}
	if !istaDecimala(staro.TempC, novo.TempC) {
		out = append(out, Izmjena{"temperatura", decimalaIliCrta(staro.TempC), decimalaIliCrta(novo.TempC)})
	}
	if !istaDecimala(staro.FlowM3s, novo.FlowM3s) {
		out = append(out, Izmjena{"protok", decimalaIliCrta(staro.FlowM3s), decimalaIliCrta(novo.FlowM3s)})
	}
	if !istaDecimala(staro.RainMm, novo.RainMm) {
		out = append(out, Izmjena{"oborina", decimalaIliCrta(staro.RainMm), decimalaIliCrta(novo.RainMm)})
	}
	if staro.Observer != novo.Observer {
		out = append(out, Izmjena{"očitao", staro.Observer, novo.Observer})
	}
	if staro.Note != novo.Note {
		out = append(out, Izmjena{"napomena", staro.Note, novo.Note})
	}
	return dodajRazlikuLeda(out, staro, novo)
}

func dodajRazlikuLeda(out []Izmjena, staro, novo models.Reading) []Izmjena {
	if staro.Led != novo.Led || !istiCm(staro.LedPosto, novo.LedPosto) {
		return append(out, Izmjena{"led", staro.OpisLeda(), novo.OpisLeda()})
	}
	return out
}

func istiCm(a, b *int) bool {
	if a == nil || b == nil {
		return a == nil && b == nil
	}
	return *a == *b
}

func tekstIliCrta(s string) string { return cmp.Or(s, "—") }

// da prepoznaje potvrdu onako kako je ljudi pišu u tablici.
func da(s string) bool {
	switch strings.ToLower(strings.TrimSpace(s)) {
	case "da", "d", "x", "1", "true", "obriši", "obrisi":
		return true
	}
	return false
}

// vrijemeOcitanja prima oblik koji izvoz piše, ali i one koje Excel od njega
// napravi kad stupac proglasi datumom.
func vrijemeOcitanja(s string) (time.Time, error) {
	s = strings.TrimSpace(s)
	if s == "" {
		return time.Time{}, fmt.Errorf("vrijeme je prazno")
	}
	for _, oblik := range []string{
		"2006-01-02 15:04", "2006-01-02 15:04:05", "2006-01-02T15:04",
		"2.1.2006. 15:04", "2.1.2006 15:04", "02.01.2006 15:04", "02.01.2006. 15:04",
		"1.2.2006 15:04", "2006-01-02",
	} {
		if t, err := time.ParseInLocation(oblik, s, models.Zagreb); err == nil {
			return t.UTC(), nil
		}
	}
	return time.Time{}, fmt.Errorf("vrijeme nije čitljivo: %s", s)
}

// zadrziIzvornoVrijeme: kad je minuta iz datoteke ista kao ona koju bi izvoz
// napisao, očitanje zadrži izvorni trenutak (sa sekundama i pravim satom u
// noći povratka na zimsko vrijeme); inače vrijedi pročitano vrijeme.
func zadrziIzvornoVrijeme(staro models.Reading, procitano time.Time) time.Time {
	if staro.LocalTime().Format("2006-01-02 15:04") == procitano.In(models.Zagreb).Format("2006-01-02 15:04") {
		return staro.MeasuredAt
	}
	return procitano
}

// neobavezanCm čita vodostaj koji smije i izostati.
func neobavezanCm(s string) (*int, error) {
	s = strings.TrimSpace(s)
	if s == "" {
		return nil, nil
	}
	s = strings.ReplaceAll(s, " ", "")
	s = strings.TrimSuffix(s, "cm")
	// Excel zna cijeli broj prikazati kao 123,00
	if zarez := strings.IndexAny(s, ",."); zarez >= 0 {
		rep := strings.TrimRight(s[zarez+1:], "0")
		if rep != "" {
			return nil, fmt.Errorf("vodostaj se vodi u punim centimetrima: %s", s)
		}
		s = s[:zarez]
	}
	v, err := strconv.Atoi(s)
	if err != nil {
		return nil, fmt.Errorf("nije cijeli broj: %s", s)
	}
	return &v, nil
}

// PregledOcitanja je ono što se pokaže prije nego što se išta upiše.
type PregledOcitanja struct {
	GaugeName  string
	BackURL    string
	PotvrdaURL string
	Redci      []RedakOcitanja
	Izmjena    int
	Brisanja   int
	Greske     int
	Netaknuto  int
	Datoteka   string
}

// HandleOcitanjaUvoz prima vraćenu datoteku i pokazuje što bi se promijenilo.
func (h *ReadingsHandler) HandleOcitanjaUvoz(w http.ResponseWriter, r *http.Request) {
	station, structure, ok := h.letvaIzPutanje(w, r)
	if !ok {
		return
	}
	back := povratakIspravaka(station, structure)
	_, perms := h.base(r)
	if !h.smijeMijenjati(perms, station, structure) {
		redirectWith(w, r, back, "error", "Nemaš pravo mijenjati očitanja ove letve")
		return
	}
	if err := r.ParseMultipartForm(16 << 20); err != nil {
		redirectWith(w, r, back, "error", "Datoteka nije primljena: "+err.Error())
		return
	}
	f, zaglavlje, err := r.FormFile("datoteka")
	if err != nil {
		redirectWith(w, r, back, "error", "Odaberi datoteku")
		return
	}
	defer f.Close()
	sadrzaj, err := procitajDatoteku(f, 32<<20)
	if err != nil {
		redirectWith(w, r, back, "error", err.Error())
		return
	}

	postojeca, bezArhive, err := h.ocitanjaLetve(r, station, structure)
	if err != nil {
		redirectWith(w, r, back, "error", err.Error())
		return
	}
	redci, err := citajOcitanja(sadrzaj, postojeca)
	if err != nil {
		redirectWith(w, r, back, "error", err.Error())
		return
	}
	objasniNepoznata(redci, bezArhive)
	oznaciIzvanRasponaIspravaka(redci, h.letveIspravaka(r, station, structure), time.Now())
	ctx := r.Context()
	oznaciRetkeBezPrava(redci,
		func(rd *models.Reading) bool { return h.readingService.CanDelete(ctx, perms, rd) },
		func(rd *models.Reading) bool { return h.readingService.CanEdit(ctx, perms, rd) })

	ime, _ := gaugeNames(station, structure)
	data := PregledOcitanja{
		GaugeName: ime, BackURL: back, Redci: redci, Datoteka: zaglavlje.Filename,
		// potvrda ide na letvu ili objekt, ne na povratak: povratak je kartica Uvoz i izvoz
		PotvrdaURL: vezaLetve(station, structure) + "/ocitanja/potvrdi",
	}
	for _, x := range redci {
		switch {
		case x.Greska != "":
			data.Greske++
		case x.Brisati:
			data.Brisanja++
		case len(x.Izmjene) > 0:
			data.Izmjena++
		default:
			data.Netaknuto++
		}
	}
	h.pokaziPregledIspravaka(w, r, &data)
}

// letveIspravaka su letve očitanja koja datoteka ispravlja
func (h *ReadingsHandler) letveIspravaka(r *http.Request, station *models.Station, structure *models.Structure) service.LetveOcitanja {
	if structure != nil {
		return h.readingService.LetveOcitanja(r.Context(), &models.Reading{StructureID: structure.ID.String()})
	}
	return service.LetveOcitanja{station}
}

// pokaziPregledIspravaka iscrtava pregled na stranici letve ili objekta, na
// mjestu kartice „Uvoz i izvoz”, istim rasporedom kao pregled unosa
// (goCOP-m3, 12 · Letva Batina · pregled ispravaka)
func (h *ReadingsHandler) pokaziPregledIspravaka(w http.ResponseWriter, r *http.Request, p *PregledOcitanja) {
	data, _, ok := h.podaciOcitanja(w, r)
	if !ok {
		return
	}
	data.LetvaStranica, data.PregledIspravaka = "uvoz", p
	if err := h.tmplHistory.ExecuteTemplate(w, "reading_history.html", data); err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
	}
}

// HandleOcitanjaPotvrda upisuje ispravke koje je čovjek vidio i potvrdio.
// Datoteka se ne čita ponovno: upisuje se samo ono što je bilo na zaslonu, i
// to redak po redak kroz servis, pa svaka izmjena prolazi iste provjere i
// istu knjigu verzija kao izmjena jednog očitanja.
func (h *ReadingsHandler) HandleOcitanjaPotvrda(w http.ResponseWriter, r *http.Request) {
	station, structure, ok := h.letvaIzPutanje(w, r)
	if !ok {
		return
	}
	back := povratakIspravaka(station, structure)
	_, perms := h.base(r)
	if !h.smijeMijenjati(perms, station, structure) {
		redirectWith(w, r, back, "error", "Nemaš pravo mijenjati očitanja ove letve")
		return
	}
	if err := r.ParseForm(); err != nil {
		redirectWith(w, r, back, "error", "Neispravan zahtjev")
		return
	}
	postojeca, bezArhive, err := h.ocitanjaLetve(r, station, structure)
	if err != nil {
		redirectWith(w, r, back, "error", err.Error())
		return
	}

	letve := h.letveIspravaka(r, station, structure)
	var promijenjeno, obrisano int
	var preskoceno, greske []string
	for i, sirovID := range r.Form["id"] {
		id, err := uuid.Parse(sirovID)
		if err != nil {
			continue
		}
		staro, ima := postojeca[id]
		if !ima {
			greske = append(greske, porukaNestalog(bezArhive))
			continue
		}
		if nth(r.Form["stanje"], i) != stanjeOcitanja(staro) {
			preskoceno = append(preskoceno, staro.LocalTime().Format("2.1.2006. 15:04"))
			continue
		}
		if da(nth(r.Form["obrisi"], i)) {
			if _, err := h.readingService.Delete(r.Context(), perms, id); err != nil {
				greske = append(greske, porukaGreskeOcitanja("brisanje iz tablice", err, false))
				continue
			}
			obrisano++
			continue
		}
		novo, err := primijeniPoljaPotvrde(staro, r.Form, i)
		if err != nil {
			greske = append(greske, err.Error())
			continue
		}
		if len(razlike(staro, novo)) == 0 {
			continue
		}
		if err := jedinicaIspravka(letve, staro, &novo); err != nil {
			greske = append(greske, err.Error())
			continue
		}
		if err := h.readingService.Update(r.Context(), perms, &novo); err != nil {
			greske = append(greske, porukaGreskeOcitanja("ispravak iz tablice", err, false))
			continue
		}
		promijenjeno++
	}

	vrsta, poruka := ishodPotvrdeOcitanja(promijenjeno, obrisano, preskoceno, greske)
	redirectWith(w, r, back, vrsta, poruka)
}

var primjenaPoljaPotvrde = map[string]func(*models.Reading, url.Values, int) error{
	"vrijeme": func(novo *models.Reading, f url.Values, i int) error {
		kad, err := time.Parse(time.RFC3339, nth(f["vrijeme"], i))
		if err != nil {
			return fmt.Errorf("vrijeme nije čitljivo")
		}
		novo.MeasuredAt = kad.UTC()
		return nil
	},
	"vodostaj": func(novo *models.Reading, f url.Values, i int) error {
		novo.LevelCm = cmIzObrasca(nth(f["vodostaj"], i))
		return nil
	},
	"nizvodni": func(novo *models.Reading, f url.Values, i int) error {
		novo.Level2Cm = cmIzObrasca(nth(f["nizvodni"], i))
		return nil
	},
	"temperatura": func(novo *models.Reading, f url.Values, i int) error {
		return postaviDecimalu(&novo.TempC, f, "temperatura", i)
	},
	"protok": func(novo *models.Reading, f url.Values, i int) error {
		return postaviDecimalu(&novo.FlowM3s, f, "protok", i)
	},
	"oborina": func(novo *models.Reading, f url.Values, i int) error {
		return postaviDecimalu(&novo.RainMm, f, "oborina", i)
	},
	"očitao": func(novo *models.Reading, f url.Values, i int) error {
		novo.Observer = strings.TrimSpace(nth(f["ocitao"], i))
		return nil
	},
	"napomena": func(novo *models.Reading, f url.Values, i int) error {
		novo.Note = strings.TrimSpace(nth(f["napomena"], i))
		return nil
	},
	"led": primijeniLedPotvrde,
}

func primijeniLedPotvrde(novo *models.Reading, f url.Values, i int) error {
	led := strings.TrimSpace(nth(f["led"], i))
	if led == "" && novo.Led != "" {
		return fmt.Errorf("led se briše na stranici očitanja")
	}
	posto, err := neobavezanPosto(nth(f["led_posto"], i))
	if err != nil {
		return err
	}
	novo.Led, novo.LedPosto = led, posto
	return novo.ProvjeriLed()
}

func postaviDecimalu(dst **float64, f url.Values, naziv string, i int) error {
	v, err := decimalaIzObrasca(nth(f[naziv], i))
	if err != nil {
		return err
	}
	*dst = v
	return nil
}

func primijeniPoljaPotvrde(staro models.Reading, f url.Values, i int) (models.Reading, error) {
	novo := staro
	for _, naziv := range strings.Split(nth(f["polja"], i), ",") {
		fn, ok := primjenaPoljaPotvrde[strings.TrimSpace(naziv)]
		if !ok {
			continue
		}
		if err := fn(&novo, f, i); err != nil {
			return staro, err
		}
	}
	return novo, nil
}

// popisPreskocenih nabraja vremena preskočenih redaka, najviše pet: poruka ide
// kroz adresu stranice, a dvaput poslana potvrda preskoči sve retke.
func popisPreskocenih(preskoceno []string) string {
	const najvise = 5
	if len(preskoceno) <= najvise {
		return strings.Join(preskoceno, ", ")
	}
	return fmt.Sprintf("%s i još %d", strings.Join(preskoceno[:najvise], ", "), len(preskoceno)-najvise)
}

func porukaPreskocenih(preskoceno []string) string {
	n := len(preskoceno)
	if n == 0 {
		return ""
	}
	return fmt.Sprintf("%s %d %s (%s) — ponovno %s pregledaj.",
		models.UzBrojHR(n, "Preskočen", "Preskočena", "Preskočeno"),
		n,
		models.UzBrojHR(n, "redak jer se u međuvremenu promijenio", "retka jer su se u međuvremenu promijenila", "redaka jer su se u međuvremenu promijenili"),
		popisPreskocenih(preskoceno),
		models.UzBrojHR(n, "ga", "ih", "ih"))
}

func dodajPorukePotvrde(poruka string, preskoceno, greske []string) string {
	if p := porukaPreskocenih(preskoceno); p != "" {
		poruka += " " + p
	}
	if len(greske) > 0 {
		poruka += fmt.Sprintf(" %d %s: %s", len(greske), models.UzBrojHR(len(greske), "redak nije prošao", "retka nisu prošla", "redaka nije prošlo"), greske[0])
	}
	return poruka
}

func ishodPotvrdeOcitanja(promijenjeno, obrisano int, preskoceno, greske []string) (string, string) {
	if promijenjeno == 0 && obrisano == 0 {
		poruka := "Nijedan redak nije promijenjen"
		if len(greske) > 0 {
			poruka += ": " + greske[0]
		}
		if p := porukaPreskocenih(preskoceno); p != "" {
			poruka += ". " + p
		}
		return "error", poruka
	}
	poruka := fmt.Sprintf("Ispravljeno %s", ocitanja(promijenjeno))
	if obrisano > 0 {
		poruka += fmt.Sprintf(", obrisano %s", ocitanja(obrisano))
	}
	return "success", dodajPorukePotvrde(poruka+". Svaka izmjena ostaje zapisana.", preskoceno, greske)
}

// smijeMijenjati otvara ispravak iz datoteke onome tko smije upisati
// očitanje na letvu. Što smije u kojem retku odlučuje pravo ispravka i
// brisanja pojedinog očitanja: u pregledu oznaciRetkeBezPrava, pri upisu
// servis.
func (h *ReadingsHandler) smijeMijenjati(perms *models.UserPermissions,
	station *models.Station, structure *models.Structure) bool {
	if structure != nil {
		return h.readingService.CanRecordStructure(perms, structure)
	}
	return h.readingService.CanRecordStation(perms, station)
}

// oznaciRetkeBezPrava označava kao grešku redak koji osoba ne smije
// promijeniti: brisanje po pravu brisanja, ispravak po pravu ispravka tog
// očitanja (Odluke (8. 10. 2026.), pitanje 9). Servis to isto provjerava pri
// upisu, ali pregled ne smije ponuditi ono što bi upis poslije odbio.
func oznaciRetkeBezPrava(redci []RedakOcitanja, smijeObrisati, smijeIspraviti func(*models.Reading) bool) {
	for i := range redci {
		red := &redci[i]
		switch {
		case !red.Mijenja():
		case red.Staro.VezanoUzObjekt():
			red.Greska = "upisano na objektu, pa se ondje i ispravlja"
		case red.Brisati && !smijeObrisati(&red.Staro):
			red.Greska = "nemaš pravo brisati ovo očitanje"
		case !red.Brisati && !smijeIspraviti(&red.Staro):
			red.Greska = "nemaš pravo ispraviti ovo očitanje"
		}
	}
}

const (
	greskaNepoznatogOcitanja = "tog očitanja nema na ovoj letvi — je li datoteka s druge?"
	greskaOcitanjaIzArhive   = "tog očitanja nema u bazi, a arhiva vodostaja sad nije otvorena; pokušaj ponovno kasnije"
)

// objasniNepoznata: uz zatvorenu arhivu nepoznato očitanje ne mora biti s druge
// letve, nego starije očitanje koje drži arhiva.
func objasniNepoznata(redci []RedakOcitanja, bezArhive bool) {
	for i := range redci {
		if bezArhive && redci[i].Greska == greskaNepoznatogOcitanja {
			redci[i].Greska = greskaOcitanjaIzArhive
		}
	}
}

func porukaNestalog(bezArhive bool) string {
	if bezArhive {
		return greskaOcitanjaIzArhive
	}
	return "očitanje više ne postoji"
}

// ocitanjaLetve vraća sva očitanja letve po identifikatoru. Kad starija drži
// zatvorena arhiva, vraća ona iz baze i true, pa se novija i dalje daju
// ispraviti.
func (h *ReadingsHandler) ocitanjaLetve(r *http.Request,
	station *models.Station, structure *models.Structure) (map[uuid.UUID]models.Reading, bool, error) {
	f := repository.ReadingFilter{}
	if structure != nil {
		f.StructureID = structure.ID.String()
	} else {
		f.StationID = station.ID.String()
	}
	sve, err := h.readingService.List(r.Context(), f)
	bezArhive := errors.Is(err, repository.ErrArhivaZaboravljenih)
	if err != nil && !bezArhive {
		return nil, false, err
	}
	out := make(map[uuid.UUID]models.Reading, len(sve))
	for _, rd := range sve {
		out[rd.ID] = rd
	}
	return out, bezArhive, nil
}

func cmIzObrasca(s string) *int {
	s = strings.TrimSpace(s)
	if s == "" {
		return nil
	}
	v, err := strconv.Atoi(s)
	if err != nil {
		return nil
	}
	return &v
}

func ocitanja(n int) string {
	return fmt.Sprintf("%d %s", n, models.UzBrojHR(n, "očitanje", "očitanja", "očitanja"))
}

func istaDecimala(a, b *float64) bool {
	if a == nil || b == nil {
		return a == nil && b == nil
	}
	return math.Abs(*a-*b) < 1e-9
}
