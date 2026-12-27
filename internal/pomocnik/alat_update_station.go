package pomocnik

import (
	"context"
	"encoding/json"
	"fmt"
	"math"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/google/uuid"

	"gocop/internal/hydro"
	"gocop/internal/models"
	"gocop/internal/service"
)

// Alat update_station (prvi alat za upis, Odluke (9. 12. 2026.)): položaj
// i veze letve, isto što kartica letve u Registrima nudi za ta polja —
// koordinate, stacionaža, voda iz registra i oznaka „traži pregled” s
// napomenom. Kota nule i pragovi namjerno nisu tu; oni ostaju samo u
// obrascu. Ništa se ne briše: polje koje ulaz ne nosi ostaje kakvo jest, a
// vodu se ne može ukloniti.

// UredjivanjeLetava je izmjena letve kao na kartici (service.StationService)
type UredjivanjeLetava interface {
	ProvjeriIzmjenu(perms *models.UserPermissions, station *models.Station) error
	UpdateStation(ctx context.Context, perms *models.UserPermissions, station *models.Station) error
}

// VodaLetve je veza letve na vodu iz registra (service.WatercourseService),
// kao gumb „Spremi vodotok” na kartici
type VodaLetve interface {
	SetStationWatercourse(ctx context.Context, perms *models.UserPermissions, stationID, watercourseCode string) error
}

// IzvoriUpisa su servisi alata za upis; Sat nil je time.Now
type IzvoriUpisa struct {
	Dnevnici    IspravakDnevnika
	Ustroj      Ustroj
	Ocitanja    UpisOcitanja
	Sat         func() time.Time
	Letve       Letve
	Vode        Vode
	Uredjivanje UredjivanjeLetava
	VodaLetve   VodaLetve
	Tok         TokVode
	Prijedlozi  *Prijedlozi
	// Ispravak i Podrijetla su za ispravak preuzetih očitanja: baza
	// očitanja i podrijetla preuzetih očitanja koja se smiju ispravljati
	Ispravak   IspravakPreuzetih
	Podrijetla []string
}

// AlatiUpisa su alati za upis; Servis ih daje samo /mcp-u i samo ključu s
// uključenim upisom
func AlatiUpisa(iz IzvoriUpisa) []Alat {
	if iz.Sat == nil {
		iz.Sat = time.Now
	}
	if iz.Prijedlozi == nil {
		iz.Prijedlozi = NoviPrijedlozi(iz.Sat)
	}
	return []Alat{alatUpdateStation(iz), alatSetWatercourseLine(iz), alatCorrectJournalEntries(iz), alatRecordManualReadings(iz),
		alatCorrectStationReadings(iz)}
}

// najviseZnakovaPolja je granica teksta stacionaže i napomene za pregled
const najviseZnakovaPolja = 300

// Polja letve koja alat mijenja, kako ih vidi model
const (
	poljeSirina   = "latitude"
	poljeDuzina   = "longitude"
	poljeStac     = "stationing"
	poljeVoda     = "watercourse_code"
	poljePregled  = "needs_review"
	poljeNapomena = "review_note"
)

// nazivPolja je polje riječima korisnika
var nazivPolja = map[string]string{
	poljeSirina:   "geografska širina",
	poljeDuzina:   "geografska dužina",
	poljeStac:     "stacionaža",
	poljeVoda:     "voda iz registra",
	poljePregled:  "traži pregled",
	poljeNapomena: "napomena za pregled",
}

// ulazLetve je ulaz alata update_station
type ulazLetve struct {
	Station     string   `json:"station"`
	Latitude    *float64 `json:"latitude"`
	Longitude   *float64 `json:"longitude"`
	Stationing  *string  `json:"stationing"`
	Watercourse *string  `json:"watercourse_code"`
	NeedsReview *bool    `json:"needs_review"`
	ReviewNote  *string  `json:"review_note"`
	PotvrdaUpisa
}

// PromjenaJa je jedno polje „staro → novo”
type PromjenaJa struct {
	Field string `json:"field"`
	Label string `json:"label"`
	Old   string `json:"old"`
	New   string `json:"new"`
}

// PrijedlogLetveJa je prijedlog izmjene letve; ništa još nije upisano
type PrijedlogLetveJa struct {
	Proposal  string       `json:"proposal,omitempty"`
	ExpiresAt *time.Time   `json:"expires_at,omitempty"`
	Station   string       `json:"station"`
	Code      string       `json:"code"`
	Changes   []PromjenaJa `json:"changes"`
	Warnings  []string     `json:"warnings,omitempty"`
	Note      string       `json:"note"`
}

// UpisLetveJa je izvršen upis
type UpisLetveJa struct {
	Station string       `json:"station"`
	Code    string       `json:"code"`
	Changes []PromjenaJa `json:"changes"`
	Note    string       `json:"note"`
}

// Trag je ono što ide u zapis poziva: letva i svako upisano polje „staro →
// novo”; prazno kad ništa nije upisano
func (u *UpisLetveJa) Trag() string {
	if u == nil || len(u.Changes) == 0 {
		return ""
	}
	dijelovi := make([]string, 0, len(u.Changes))
	for _, p := range u.Changes {
		dijelovi = append(dijelovi, fmt.Sprintf("%s: %q → %q", p.Field, p.Old, p.New))
	}
	return fmt.Sprintf("update_station %s: %s", u.Code, strings.Join(dijelovi, "; "))
}

// izmjenaLetve je ono što prijedlog pamti do potvrde
type izmjenaLetve struct {
	ID        uuid.UUID
	Promjene  []PromjenaJa
	ulaz      ulazLetve
	voda      string // šifra vode iz registra; prazno: voda se ne mijenja
	nazivVode string
}

func alatUpdateStation(iz IzvoriUpisa) Alat {
	return Alat{
		Ime: "update_station",
		Opis: "Mijenja položaj i veze letve: koordinate (WGS84), stacionažu, vodu iz registra i oznaku traži pregled s " +
			"napomenom. Prvi poziv ništa ne upisuje, nego vraća prijedlog staro → novo; pokaži ga korisniku, a tek kad " +
			"potvrdi, pozovi alat s proposal i confirm=true. Šalji samo polja koja se mijenjaju. Kotu nule i pragove alat " +
			"ne mijenja, ni ne briše ništa.",
		Modul:  models.ModuleRegisters,
		Upis:   true,
		Ucinak: UpisMijenja,
		Ulaz: json.RawMessage(`{"type":"object","properties":{` +
			`"station":{"type":"string","description":"Šifra, ime ili identifikator letve."},` +
			`"latitude":{"type":"number","description":"Geografska širina u stupnjevima (WGS84)."},` +
			`"longitude":{"type":"number","description":"Geografska dužina u stupnjevima (WGS84)."},` +
			`"stationing":{"type":"string","description":"Stacionaža letve kako se piše na kartici, npr. rkm 271+900."},` +
			`"watercourse_code":{"type":"string","description":"Šifra vode iz registra (list_watercourses) na kojoj letva stoji."},` +
			`"needs_review":{"type":"boolean","description":"Letva traži pregled podataka."},` +
			`"review_note":{"type":"string","description":"Napomena uz pregled: što treba provjeriti."},` +
			SvojstvaPotvrde + `},"additionalProperties":false}`),
		Izvedi: func(ctx context.Context, k Korisnik, ulaz json.RawMessage) (any, error) {
			var u ulazLetve
			if err := json.Unmarshal(ulaz, &u); err != nil {
				return nil, upitaZbog(err, "Ulaz alata update_station nije ispravan: %v.", err)
			}
			potvrda, err := u.Potvrda()
			if err != nil {
				return nil, err
			}
			if potvrda {
				return iz.upisiLetvu(ctx, k, u.Proposal)
			}
			return iz.predloziLetvu(ctx, k, u)
		},
	}
}

// predloziLetvu slaže prijedlog i pamti ga do potvrde
func (iz IzvoriUpisa) predloziLetvu(ctx context.Context, k Korisnik, u ulazLetve) (*PrijedlogLetveJa, error) {
	st, err := IzvoriOcitanja{Letve: iz.Letve}.letvaPoOznaci(ctx, strings.TrimSpace(u.Station))
	if err != nil {
		return nil, err
	}
	if err := iz.Uredjivanje.ProvjeriIzmjenu(k.Perms, st); err != nil {
		return nil, upitaZbog(err, "Korisnik nema pravo mijenjati letvu %s, pa ništa nije predloženo ni upisano. "+
			"Reci mu to; letvu mijenja tko smije uređivati barem jednu njezinu dionicu.", st.Name)
	}
	izm, err := iz.izmjenaLetve(ctx, st, u)
	if err != nil {
		return nil, err
	}
	out := &PrijedlogLetveJa{Station: st.Name, Code: st.Code, Changes: izm.Promjene, Warnings: upozorenjaLetve(st, u)}
	if len(izm.Promjene) == 0 {
		out.Note = bezPromjeneLetve(st, u)
		return out, nil
	}
	oznaka, istjece := iz.Prijedlozi.Spremi(k, "update_station", izm)
	out.Proposal, out.ExpiresAt = oznaka, &istjece
	out.Note = fmt.Sprintf("Ništa još nije upisano. Pokaži korisniku ove promjene i pitaj ga; tek kad potvrdi, pozovi "+
		"update_station s proposal %q i confirm=true. Prijedlog vrijedi %d minuta.", oznaka, int(TrajanjePrijedloga.Minutes()))
	return out, nil
}

// izmjenaLetve provjerava ulaz i slaže promjene prema letvi kakva je sada
func (iz IzvoriUpisa) izmjenaLetve(ctx context.Context, st *models.Station, u ulazLetve) (izmjenaLetve, error) {
	izm := izmjenaLetve{ID: st.ID, ulaz: u}
	if err := provjeriUlazLetve(u, st.Stationing); err != nil {
		return izm, err
	}
	if u.NeedsReview != nil && !*u.NeedsReview && service.NapomenaCovjeka(st) {
		return izm, upita("Letva %s ima napomenu za pregled koju je upisao operater: „%s”. Isključivanje pregleda "+
			"obrisalo bi je, pa ništa nije predloženo. Pregled se isključuje na kartici letve.", st.Name, st.ReviewNote)
	}
	var w *models.Watercourse
	if u.Watercourse != nil {
		v, err := iz.vodaRegistra(ctx, *u.Watercourse)
		if err != nil {
			return izm, err
		}
		if v.Code != st.WatercourseCode {
			w, izm.voda, izm.nazivVode = &v, v.Code, v.Name
		}
	}
	izm.Promjene = promjeneLetve(st, u, w)
	return izm, nil
}

// promjeneLetve su polja koja se stvarno mijenjaju, redom kao na kartici;
// w je nova voda ili nil kad se voda ne mijenja
func promjeneLetve(st *models.Station, u ulazLetve, w *models.Watercourse) []PromjenaJa {
	var out []PromjenaJa
	dodaj := func(polje, staro string, novo *string) {
		if novo != nil && staro != *novo {
			out = append(out, PromjenaJa{Field: polje, Label: nazivPolja[polje], Old: staro, New: *novo})
		}
	}
	dodaj(poljeSirina, koordinata(st.Latitude), koordinataUlaza(u.Latitude))
	dodaj(poljeDuzina, koordinata(st.Longitude), koordinataUlaza(u.Longitude))
	dodaj(poljeStac, st.Stationing, obrezano(u.Stationing))
	if w != nil {
		novo := opisVode(w.Code, w.Name)
		dodaj(poljeVoda, opisVode(st.WatercourseCode, st.Watercourse), &novo)
	}
	// pregled i napomena kakvi će stvarno biti spremljeni, po pravilu kartice
	if u.NeedsReview != nil || u.ReviewNote != nil {
		poslije := pregledPoslije(st, u)
		pregled := daNe(poslije.NeedsReview)
		dodaj(poljePregled, daNe(st.NeedsReview), &pregled)
		dodaj(poljeNapomena, st.ReviewNote, &poslije.ReviewNote)
	}
	return out
}

// pregledPoslije je letva s poslanim pregledom i napomenom nakon pravila
// koje primjenjuje spremanje kartice (service.PregledPriSpremanju)
func pregledPoslije(st *models.Station, u ulazLetve) models.Station {
	poslije := *st
	if u.NeedsReview != nil {
		poslije.NeedsReview = *u.NeedsReview
	}
	if s := obrezano(u.ReviewNote); s != nil {
		poslije.ReviewNote = *s
	}
	service.PregledPriIzmjeni(&poslije)
	return poslije
}

// koordinataUlaza je koordinata iz ulaza kao tekst; nil kad je nema
func koordinataUlaza(v *float64) *string {
	if v == nil {
		return nil
	}
	s := koordinata(v)
	return &s
}

// obrezano je tekst bez razmaka na rubovima; nil ostaje nil
func obrezano(v *string) *string {
	if v == nil {
		return nil
	}
	s := strings.TrimSpace(*v)
	return &s
}

// provjeriUlazLetve: barem jedno polje, koordinate u rasponu, tekst ne
// prazan i ne predug
func provjeriUlazLetve(u ulazLetve, staraStacionaza string) error {
	if u.Latitude == nil && u.Longitude == nil && u.Stationing == nil && u.Watercourse == nil &&
		u.NeedsReview == nil && u.ReviewNote == nil {
		return upita("Pošalji barem jedno polje koje se mijenja: latitude, longitude, stationing, " +
			"watercourse_code, needs_review ili review_note.")
	}
	if izvanRaspona(u.Latitude, 90) {
		return upita("Geografska širina mora biti između −90 i 90 stupnjeva (WGS84), ne u metrima.")
	}
	if izvanRaspona(u.Longitude, 180) {
		return upita("Geografska dužina mora biti između −180 i 180 stupnjeva (WGS84), ne u metrima.")
	}
	return provjeriTekstoveLetve(u, staraStacionaza)
}

// izvanRaspona: koordinata je poslana, a nije broj ili je veća od granice
func izvanRaspona(v *float64, granica float64) bool {
	return v != nil && (math.IsNaN(*v) || math.Abs(*v) > granica)
}

// provjeriTekstoveLetve: poslan tekst nije prazan ni predug, a stacionaža
// nije dvosmislen kilometar
func provjeriTekstoveLetve(u ulazLetve, staraStacionaza string) error {
	for _, t := range []struct {
		polje string
		v     *string
	}{{poljeStac, u.Stationing}, {poljeNapomena, u.ReviewNote}, {poljeVoda, u.Watercourse}} {
		if t.v == nil {
			continue
		}
		if strings.TrimSpace(*t.v) == "" {
			return upita("Polje %s ne može biti prazno: alat ništa ne briše. Brisanje je samo na kartici letve.", t.polje)
		}
		if utf8.RuneCountInString(*t.v) > najviseZnakovaPolja {
			return upita("Polje %s ima najviše %d znakova.", t.polje, najviseZnakovaPolja)
		}
	}
	return provjeriStacionazuLetve(u.Stationing, staraStacionaza)
}

// provjeriStacionazuLetve odbija dvosmislen kilometar (npr. „rkm 12.500”)
// istom provjerom i porukom kao obrazac letve; već spremljen zapis ostaje.
func provjeriStacionazuLetve(upisano *string, spremljeno string) error {
	if upisano == nil || strings.TrimSpace(*upisano) == strings.TrimSpace(spremljeno) {
		return nil
	}
	if tisuce, decimalno, da := hydro.DvosmislenKm(*upisano); da {
		return upita("U polju „Stacionaža” piše „%s”, a ne zna se je li to „%s” ili „%s”. Upiši kilometar na jedan od ta dva načina.",
			strings.TrimSpace(*upisano), decimalno, tisuce)
	}
	return nil
}

// vodaRegistra je voda iz registra po šifri (ili po jedinom točnom nazivu)
func (iz IzvoriUpisa) vodaRegistra(ctx context.Context, oznaka string) (models.Watercourse, error) {
	oznaka = strings.TrimSpace(oznaka)
	vode, err := iz.Vode.ListWatercourses(ctx, "", "", false)
	if err != nil {
		return models.Watercourse{}, err
	}
	var poNazivu []models.Watercourse
	for _, w := range vode {
		if strings.EqualFold(w.Code, oznaka) {
			return w, nil
		}
		if strings.EqualFold(w.Name, oznaka) || strings.EqualFold(w.OfficialName, oznaka) {
			poNazivu = append(poNazivu, w)
		}
	}
	if len(poNazivu) == 1 {
		return poNazivu[0], nil
	}
	return models.Watercourse{}, upita("Vode %q nema u registru pod tom šifrom ili je više voda tog naziva. "+
		"Nađi šifru alatom list_watercourses pa pozovi ponovno.", oznaka)
}

// upozorenjaLetve javljaju što će program sam promijeniti uz upis
func upozorenjaLetve(st *models.Station, u ulazLetve) []string {
	var out []string
	if u.NeedsReview != nil && !*u.NeedsReview && !st.HasUsableThresholds() {
		out = append(out, "Letva nema nijedan prag u centimetrima, pa program oznaku traži pregled ostavlja uključenom.")
	}
	if s := obrezano(u.ReviewNote); s != nil && pregledPoslije(st, u).ReviewNote != *s {
		out = append(out, "Napomena za pregled sprema se samo kad letva traži pregled; pošalji i needs_review=true.")
	}
	if u.NeedsReview != nil && *u.NeedsReview && !pregledPoslije(st, u).NeedsReview {
		out = append(out, "Letva ima pragove, pa pregled ostaje uključen samo uz napomenu: pošalji i review_note s tim što treba provjeriti.")
	}
	if (u.Latitude == nil) != (u.Longitude == nil) {
		out = append(out, "Mijenja se samo jedna koordinata; provjeri da druga i dalje odgovara položaju letve.")
	}
	return out
}

// bezPromjeneLetve kaže zašto se ništa ne bi promijenilo: na letvi s pragom
// traženi pregled bez napomene ne uključuje se, a inače letva već ima te podatke
func bezPromjeneLetve(st *models.Station, u ulazLetve) string {
	if u.NeedsReview != nil && *u.NeedsReview && !pregledPoslije(st, u).NeedsReview {
		return "Ništa se ne bi promijenilo: pregled se na letvi s pragom ne uključuje bez napomene. Ništa nije upisano."
	}
	return "Ništa se ne bi promijenilo: letva već ima te podatke. Ništa nije upisano."
}

// upisiLetvu upisuje potvrđen prijedlog kroz isti servis kao kartica.
// Letva se čita iznova: ako se u međuvremenu promijenilo polje iz
// prijedloga, ništa se ne upisuje.
func (iz IzvoriUpisa) upisiLetvu(ctx context.Context, k Korisnik, oznaka string) (*UpisLetveJa, error) {
	podaci, err := iz.Prijedlozi.Uzmi(k, "update_station", strings.TrimSpace(oznaka))
	if err != nil {
		return nil, err
	}
	izm := podaci.(izmjenaLetve)
	st, err := postoji(iz.Letve.GetStation(ctx, izm.ID))
	if err != nil {
		return nil, err
	}
	sad, err := iz.izmjenaLetve(ctx, st, izm.ulaz)
	if err != nil {
		return nil, err
	}
	if !slices.Equal(sad.Promjene, izm.Promjene) {
		return nil, upitaZbog(ErrPrijedlog, "Letva %s se promijenila otkad je prijedlog složen, pa ništa nije upisano. "+
			"Napravi novi prijedlog i pokaži ga korisniku.", st.Name)
	}
	if upisano, err := iz.primijeniLetvu(ctx, k, st, izm); err != nil {
		return &UpisLetveJa{Station: st.Name, Code: st.Code, Changes: upisano}, err
	}
	return &UpisLetveJa{Station: st.Name, Code: st.Code, Changes: izm.Promjene,
		Note: fmt.Sprintf("Upisano na letvi %s: %d %s, izvor pomoćnik (MCP).", st.Name, len(izm.Promjene),
			models.UzBrojHR(len(izm.Promjene), "promjena", "promjene", "promjena"))}, nil
}

// primijeniLetvu: polja kartice kroz UpdateStation, voda kroz
// SetStationWatercourse (kao zaseban gumb na kartici). Uz grešku vraća
// promjene koje su ipak upisane.
func (iz IzvoriUpisa) primijeniLetvu(ctx context.Context, k Korisnik, st *models.Station, izm izmjenaLetve) ([]PromjenaJa, error) {
	if karticaSeMijenja(izm.Promjene) {
		postaviKarticu(st, izm.ulaz)
		if err := iz.Uredjivanje.UpdateStation(ctx, k.Perms, st); err != nil {
			return nil, upitaZbog(err, "Letva %s nije spremljena: %v. Ništa nije upisano.", st.Name, err)
		}
	}
	if izm.voda == "" {
		return izm.Promjene, nil
	}
	if err := iz.VodaLetve.SetStationWatercourse(ctx, k.Perms, st.ID.String(), izm.voda); err != nil {
		return bezVode(izm.Promjene), upitaZbog(err, "Voda letve %s nije spremljena: %v.%s", st.Name, err, napolaUpisano(izm.Promjene))
	}
	return izm.Promjene, nil
}

// postaviKarticu upisuje poslana polja kartice u letvu
func postaviKarticu(st *models.Station, u ulazLetve) {
	if u.Latitude != nil {
		st.Latitude = koordinata6(*u.Latitude)
	}
	if u.Longitude != nil {
		st.Longitude = koordinata6(*u.Longitude)
	}
	if s := obrezano(u.Stationing); s != nil {
		st.Stationing = *s
	}
	if u.NeedsReview != nil {
		st.NeedsReview = *u.NeedsReview
	}
	if s := obrezano(u.ReviewNote); s != nil {
		st.ReviewNote = *s
	}
}

// bezVode su promjene bez promjene vode
func bezVode(promjene []PromjenaJa) []PromjenaJa {
	var out []PromjenaJa
	for _, p := range promjene {
		if p.Field != poljeVoda {
			out = append(out, p)
		}
	}
	return out
}

// napolaUpisano: kad je kartica već spremljena, a voda nije
func napolaUpisano(promjene []PromjenaJa) string {
	if karticaSeMijenja(promjene) {
		return " Ostale promjene iz prijedloga jesu upisane; reci korisniku da je voda ostala stara."
	}
	return " Ništa nije upisano."
}

// karticaSeMijenja: prijedlog mijenja i nešto osim vode
func karticaSeMijenja(promjene []PromjenaJa) bool {
	for _, p := range promjene {
		if p.Field != poljeVoda {
			return true
		}
	}
	return false
}

// koordinata na šest decimala, kao na kartici; prazno kad je nema
func koordinata(v *float64) string {
	if v == nil {
		return ""
	}
	return fmt.Sprintf("%.6f", *v)
}

// koordinata6 je koordinata zaokružena na šest decimala
func koordinata6(v float64) *float64 {
	r := math.Round(v*1e6) / 1e6
	return &r
}

// opisVode: „Drava (hr-drava)”; prazno kad letva nema vodu iz registra
func opisVode(sifra, naziv string) string {
	if sifra == "" {
		return strings.TrimSpace(naziv)
	}
	return fmt.Sprintf("%s (%s)", strings.TrimSpace(naziv), sifra)
}

// daNe je istina riječima
func daNe(b bool) string {
	if b {
		return "da"
	}
	return "ne"
}
