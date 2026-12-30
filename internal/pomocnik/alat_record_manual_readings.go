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

	"gocop/internal/models"
	"gocop/internal/repository"
)

// Alat record_manual_readings (Odluke (9. 12. 2026.): „Da, samo skupni
// upis”): niz ručnih očitanja jedne letve iz poruka mjeritelja ili
// nadoknada zaostatka, najviše 50 u pozivu. Svakodnevni upis ide kroz
// program. Očitanje se upisuje kroz isti servis kao obrazac ručnog
// očitanja, s korisnikom ključa i izvorom „pomoćnik preko MCP-a”. Očitanje koje
// u istoj minuti već postoji preskače se, pa ponovljen poziv ništa ne
// udvostruči. Ništa se ne briše.

// UpisOcitanja je upis ručnog očitanja kao u obrascu (service.ReadingService)
type UpisOcitanja interface {
	CanRecordStation(perms *models.UserPermissions, st *models.Station) bool
	StanjeIspravka(ctx context.Context, stationID string, sada time.Time) models.StanjeIspravka
	List(ctx context.Context, f repository.ReadingFilter) ([]models.Reading, error)
	Create(ctx context.Context, perms *models.UserPermissions, rd *models.Reading) error
}

// NajviseRucnih je granica očitanja u jednom pozivu
const NajviseRucnih = 50

// blizuUredjaja je koliko daleko od ručnog očitanja se traži vrijednost
// mjernog uređaja, kao kod stanja ispravka letve
const blizuUredjaja = 90 * time.Minute

// daniIspravka: ručno očitanje starije od ovoga ne mijenja ispravak
// (ispravak po ručnom vrijedi najviše deset dana unatrag)
const daniIspravka = 10

// ulazRucnih je ulaz alata record_manual_readings
type ulazRucnih struct {
	Station  string       `json:"station"`
	Readings []rucniUlaza `json:"readings"`
	Observer string       `json:"observer"`
	PotvrdaUpisa
}

// rucniUlaza je jedno očitanje iz ulaza: vodostaj u cm ili kota vode
type rucniUlaza struct {
	At         string   `json:"at"`
	Cm         *int     `json:"cm"`
	ElevationM *float64 `json:"elevation_m"`
}

// RucnoJa je jedno ručno očitanje u prijedlogu
type RucnoJa struct {
	At         time.Time `json:"at"`
	ManualCm   int       `json:"manual_cm"`
	ElevationM *float64  `json:"elevation_m,omitempty"` // kad je upisana kota vode
	DeviceCm   *int      `json:"device_cm,omitempty"`
	DifferCm   *int      `json:"manual_minus_device_cm,omitempty"`
	SkipReason string    `json:"reason,omitempty"`
	jedinica   string    // models.Reading.Jedinica
	kota       *int      // upisana kota u cm; ona se upisuje, a ManualCm je po njoj vodostaj na letvi
}

// IspravakUpisaJa je učinak upisa na ispravak mjernog uređaja
type IspravakUpisaJa struct {
	NowCm           int  `json:"now_cm"`
	AfterCm         int  `json:"after_cm"`
	NeedsFieldCheck bool `json:"needs_field_check"`
	TooBig          bool `json:"too_big_to_correct"`
}

// PrijedlogRucnihJa je prijedlog upisa; ništa još nije upisano
type PrijedlogRucnihJa struct {
	Proposal   string           `json:"proposal,omitempty"`
	ExpiresAt  *time.Time       `json:"expires_at,omitempty"`
	Station    string           `json:"station"`
	Code       string           `json:"code"`
	Observer   string           `json:"observer"`
	WillAdd    []RucnoJa        `json:"will_add"`
	Skipped    []RucnoJa        `json:"skipped,omitempty"`
	Correction *IspravakUpisaJa `json:"correction,omitempty"`
	Note       string           `json:"note"`
}

// UpisRucnihJa je izvršen upis
type UpisRucnihJa struct {
	Station string    `json:"station"`
	Code    string    `json:"code"`
	Added   []RucnoJa `json:"added"`
	Skipped int       `json:"skipped"`
	Note    string    `json:"note"`
}

// Trag je ono što ide u zapis poziva: letva i upisana očitanja; prazno kad
// ništa nije upisano
func (u *UpisRucnihJa) Trag() string {
	if u == nil || len(u.Added) == 0 {
		return ""
	}
	dijelovi := make([]string, 0, len(u.Added))
	for _, r := range u.Added {
		dijelovi = append(dijelovi, fmt.Sprintf("%s=%d", r.At.In(models.Zagreb).Format("2006-01-02 15:04"), r.ManualCm))
	}
	return fmt.Sprintf("record_manual_readings %s: upisano %d (%s), preskočeno %d", u.Code, len(u.Added),
		strings.Join(dijelovi, ", "), u.Skipped)
}

// rucnaZaUpis je ono što prijedlog pamti do potvrde
type rucnaZaUpis struct {
	Letva      *models.Station
	Ocitanja   []RucnoJa
	Observer   string
	Preskocena int // već upisana u trenutku prijedloga
}

func alatRecordManualReadings(iz IzvoriUpisa) Alat {
	return Alat{
		Ime: "record_manual_readings",
		Opis: "Skupni upis ručnih očitanja vodostaja jedne letve iz poruka mjeritelja ili nadoknada zaostatka, najviše " +
			"50 u pozivu. Nije za svakodnevno upisivanje: jedno današnje očitanje korisnik upisuje u programu. Prvi " +
			"poziv ništa ne upisuje, nego vraća prijedlog: što bi se upisalo, što se preskače jer već postoji, razliku " +
			"prema mjernom uređaju i novi ispravak. Tek kad korisnik potvrdi, pozovi alat s proposal i confirm=true. " +
			"Na letvi akumulacije ili retencije umjesto cm možeš poslati kotu vode (elevation_m).",
		Modul:  models.ModuleReadings,
		Upis:   true,
		Ucinak: UpisSamoDodaje,
		Ulaz: json.RawMessage(`{"type":"object","properties":{` +
			`"station":{"type":"string","description":"Šifra, ime ili identifikator letve."},` +
			`"readings":{"type":"array","maxItems":50,"description":"Ručna očitanja: vrijeme (naše vrijeme, npr. 2026-12-09 07:00) i vodostaj u centimetrima, a na letvi akumulacije ili retencije cm ili elevation_m (kota vode u m n. J. m.).",` +
			`"items":{"type":"object","properties":{"at":{"type":"string"},"cm":{"type":"integer"},"elevation_m":{"type":"number"}},"required":["at"]}},` +
			`"observer":{"type":"string","description":"Tko je očitao, kako stoji u poruci. Prazno: korisnik ključa."},` +
			SvojstvaPotvrde + `},"additionalProperties":false}`),
		Izvedi: func(ctx context.Context, k Korisnik, ulaz json.RawMessage) (any, error) {
			var u ulazRucnih
			if err := json.Unmarshal(ulaz, &u); err != nil {
				return nil, upitaZbog(err, "Ulaz alata record_manual_readings nije ispravan: %v.", err)
			}
			potvrda, err := u.Potvrda()
			if err != nil {
				return nil, err
			}
			if potvrda {
				return iz.upisiRucna(ctx, k, u.Proposal)
			}
			return iz.predloziRucna(ctx, k, u)
		},
	}
}

// predloziRucna slaže prijedlog upisa i pamti ga do potvrde
func (iz IzvoriUpisa) predloziRucna(ctx context.Context, k Korisnik, u ulazRucnih) (*PrijedlogRucnihJa, error) {
	st, err := IzvoriOcitanja{Letve: iz.Letve}.letvaPoOznaci(ctx, strings.TrimSpace(u.Station))
	if err != nil {
		return nil, err
	}
	if !iz.Ocitanja.CanRecordStation(k.Perms, st) {
		return nil, upitaZbog(ErrAlatNedostupan, "Korisnik nema pravo upisati ručno očitanje na letvi %s, pa ništa nije "+
			"upisano. Reci mu to; pravo upisa daje dužnost u sektoru koji letvu prati.", st.Name)
	}
	ocitanja, err := iz.procitajRucna(st, u)
	if err != nil {
		return nil, err
	}
	nove, preskocena, err := iz.razvrstajRucna(ctx, st, ocitanja)
	if err != nil {
		return nil, err
	}
	out := &PrijedlogRucnihJa{Station: st.Name, Code: st.Code, Observer: promatrac(u.Observer, k), WillAdd: nove,
		Skipped: preskocena, Correction: iz.ucinakNaIspravak(ctx, st, nove)}
	if len(nove) == 0 {
		out.WillAdd = []RucnoJa{}
		out.Note = "Sva su ta očitanja već upisana, pa nema što upisati. Ništa nije upisano."
		return out, nil
	}
	oznaka, istjece := iz.Prijedlozi.Spremi(k, "record_manual_readings",
		rucnaZaUpis{Letva: st, Ocitanja: nove, Observer: strings.TrimSpace(u.Observer), Preskocena: len(preskocena)})
	out.Proposal, out.ExpiresAt = oznaka, &istjece
	out.Note = napomenaRucnih(out, oznaka)
	return out, nil
}

// napomenaRucnih kaže modelu što je u prijedlogu i što sad treba
func napomenaRucnih(p *PrijedlogRucnihJa, oznaka string) string {
	s := fmt.Sprintf("Ništa još nije upisano. Upisalo bi se %d %s na letvi %s", len(p.WillAdd),
		models.UzBrojHR(len(p.WillAdd), "ručno očitanje", "ručna očitanja", "ručnih očitanja"), p.Station)
	if n := len(p.Skipped); n > 0 {
		s += fmt.Sprintf(", a %d se preskače", n)
	}
	s += "."
	if c := p.Correction; c != nil {
		s += fmt.Sprintf(" Najnovije od njih postavlja novi ispravak mjernog uređaja %+d cm (sad %+d cm).", c.AfterCm, c.NowCm)
	}
	return s + fmt.Sprintf(" Pokaži korisniku prijedlog i pitaj ga; tek kad potvrdi, pozovi record_manual_readings s proposal %q "+
		"i confirm=true. Prijedlog vrijedi %d minuta.", oznaka, int(TrajanjePrijedloga.Minutes()))
}

// promatrac je tko je očitao: iz poruke ili korisnik ključa, kao u obrascu
func promatrac(upisano string, k Korisnik) string {
	if s := strings.TrimSpace(upisano); s != "" {
		return s
	}
	if k.User != nil {
		return k.User.FullName
	}
	return ""
}

// procitajRucna provjerava ulaz istim pravilima kao obrazac: broj,
// vrijeme, raspon vodostaja i dvaput isto vrijeme
func (iz IzvoriUpisa) procitajRucna(st *models.Station, u ulazRucnih) ([]RucnoJa, error) {
	if n := len(u.Readings); n == 0 || n > NajviseRucnih {
		return nil, upita("Pošalji od 1 do %d očitanja u jednom pozivu; poslano je %d. Ništa nije upisano. Više očitanja "+
			"podijeli u nekoliko poziva.", NajviseRucnih, n)
	}
	if utf8.RuneCountInString(u.Observer) > najviseZnakovaPolja {
		return nil, upita("Polje observer ima najviše %d znakova.", najviseZnakovaPolja)
	}
	sad := iz.Sat()
	out := make([]RucnoJa, 0, len(u.Readings))
	vidjena := map[time.Time]bool{}
	for i, r := range u.Readings {
		novo, err := procitajRucno(st, i+1, r, sad)
		if err != nil {
			return nil, err
		}
		if vidjena[novo.At] {
			return nil, upita("Vrijeme %s je dvaput u popisu. Ništa nije upisano; pošalji svako vrijeme jednom.", r.At)
		}
		vidjena[novo.At] = true
		out = append(out, novo)
	}
	slices.SortFunc(out, func(a, b RucnoJa) int { return a.At.Compare(b.At) })
	return out, nil
}

// procitajRucno provjerava jedno očitanje iz ulaza; redni je njegov broj u
// popisu, za poruku
func procitajRucno(st *models.Station, redni int, r rucniUlaza, sad time.Time) (RucnoJa, error) {
	if r.Cm == nil && r.ElevationM == nil {
		return RucnoJa{}, upita("Očitanje %d nema vodostaj: pošalji cm ili kotu vode (elevation_m). Ništa nije upisano.", redni)
	}
	if r.Cm != nil && r.ElevationM != nil {
		return RucnoJa{}, upita("Očitanje %d ima i cm i elevation_m; pošalji samo ono što piše u poruci. Ništa nije upisano.", redni)
	}
	t, err := procitajTrenutak(r.At, false)
	if err != nil {
		return RucnoJa{}, err
	}
	novo, err := rucnoIzUlaza(st, r.Cm, r.ElevationM)
	if err != nil {
		return RucnoJa{}, neispravnoRucno(redni, r.At, err)
	}
	novo.At = t.UTC().Truncate(time.Minute)
	if o := models.VrijemeIzvanRaspona(novo.At, sad); o != nil {
		return RucnoJa{}, neispravnoRucno(redni, r.At, o)
	}
	rd := models.Reading{StationID: st.ID.String(), MeasuredAt: novo.At, LevelCm: &novo.ManualCm, Source: models.ReadingSourceManual}
	if izvan := st.VrijednostiIzvanRaspona(rd); len(izvan) > 0 {
		return RucnoJa{}, neispravnoRucno(redni, r.At, izvan[0])
	}
	return novo, nil
}

// neispravnoRucno je greška uz koju piše koje očitanje iz popisa ne valja
func neispravnoRucno(redni int, kad string, zbog error) error {
	return upitaZbog(zbog, "Očitanje %d (%s): %s. Ništa nije upisano.", redni, kad, bezTocke(zbog))
}

// rucnoIzUlaza je jedno očitanje iz ulaza: cm na letvi ili kota vode, uz istu
// provjeru jedinice kao u obrascu
func rucnoIzUlaza(st *models.Station, cm *int, kota *float64) (RucnoJa, error) {
	if kota != nil {
		// tko piše elevation_m, jedinicu je naveo, pa i 216 vrijedi kao 216,00
		decimala := 2
		if math.Abs(*kota*100-math.Round(*kota*100)) > 1e-6 {
			decimala = 3
		}
		v, err := st.RazinaIzUnosa(*kota, decimala, models.JedinicaM)
		return RucnoJa{ManualCm: st.NaLetvu(v), ElevationM: kota, jedinica: models.JedinicaM, kota: &v}, err
	}
	if !st.UpisujeKotu() {
		return RucnoJa{ManualCm: *cm}, nil
	}
	v, err := st.RazinaIzUnosa(float64(*cm), 0, models.JedinicaCm)
	return RucnoJa{ManualCm: v, jedinica: models.JedinicaCm}, err
}

// razvrstajRucna dijeli očitanja na nova i ona koja u istoj minuti već
// postoje kao ručna, a novima dodaje vrijednost mjernog uređaja
func (iz IzvoriUpisa) razvrstajRucna(ctx context.Context, st *models.Station, ocitanja []RucnoJa) (nove, preskocena []RucnoJa, err error) {
	postojeca, err := iz.Ocitanja.List(ctx, repository.ReadingFilter{StationID: st.ID.String(),
		From: ocitanja[0].At.Add(-blizuUredjaja), To: ocitanja[len(ocitanja)-1].At.Add(blizuUredjaja)})
	if err != nil {
		return nil, nil, err
	}
	rucna := map[time.Time]bool{}
	for _, p := range postojeca {
		if p.Source == models.ReadingSourceManual {
			rucna[p.MeasuredAt.UTC().Truncate(time.Minute)] = true
		}
	}
	for _, r := range ocitanja {
		if rucna[r.At] {
			r.SkipReason = "već upisano"
			preskocena = append(preskocena, r)
			continue
		}
		if cm, ok := uredjajBlizu(postojeca, st.Umjerenje(), r.At); ok && models.JeKota(cm) == models.JeKota(r.ManualCm) {
			razlika := r.ManualCm - cm
			r.DeviceCm, r.DifferCm = &cm, &razlika
		}
		nove = append(nove, r)
	}
	return nove, preskocena, nil
}

// uredjajBlizu je vrijednost mjernog uređaja (prije ispravka, preračunata
// umjerenjem letve u) najbliža trenutku, unutar sat i pol
func uredjajBlizu(ocitanja []models.Reading, u models.Umjerenje, kad time.Time) (int, bool) {
	najblize, vrijednost, ima := blizuUredjaja+1, 0, false
	for _, o := range ocitanja {
		if o.Source != models.ReadingSourceImport || o.LevelCm == nil {
			continue
		}
		if d := o.MeasuredAt.Sub(kad).Abs(); d < najblize {
			najblize, vrijednost, ima = d, o.UredjajNaLetvi(u), true
		}
	}
	return vrijednost, ima
}

// ucinakNaIspravak: najnovije novo očitanje postavlja novi ispravak kad je
// novije od zadnjeg ručnog, iz zadnjih deset dana i uz njega ima vrijednost
// mjernog uređaja; inače nil
func (iz IzvoriUpisa) ucinakNaIspravak(ctx context.Context, st *models.Station, nove []RucnoJa) *IspravakUpisaJa {
	if len(nove) == 0 {
		return nil
	}
	zadnje := nove[len(nove)-1]
	stanje := iz.Ocitanja.StanjeIspravka(ctx, st.ID.String(), iz.Sat())
	if zadnje.DifferCm == nil || zadnje.At.Before(iz.Sat().AddDate(0, 0, -daniIspravka)) ||
		(!stanje.RucnoKad.IsZero() && !zadnje.At.After(stanje.RucnoKad)) {
		return nil
	}
	novo := models.StanjeIspravka{PomakCm: *zadnje.DifferCm}
	return &IspravakUpisaJa{NowCm: stanje.PomakCm, AfterCm: novo.PomakCm, NeedsFieldCheck: novo.TrebaTeren(),
		TooBig: novo.PrevelikIspravak()}
}

// upisiRucna upisuje potvrđen prijedlog očitanje po očitanje kroz servis
// očitanja; ono što je u međuvremenu upisano preskače se
func (iz IzvoriUpisa) upisiRucna(ctx context.Context, k Korisnik, oznaka string) (*UpisRucnihJa, error) {
	podaci, err := iz.Prijedlozi.Uzmi(k, "record_manual_readings", strings.TrimSpace(oznaka))
	if err != nil {
		return nil, err
	}
	z := podaci.(rucnaZaUpis)
	nove, preskocena, err := iz.razvrstajRucna(ctx, z.Letva, z.Ocitanja)
	if err != nil {
		return nil, err
	}
	out := &UpisRucnihJa{Station: z.Letva.Name, Code: z.Letva.Code, Added: []RucnoJa{}, Skipped: z.Preskocena + len(preskocena)}
	for _, r := range nove {
		cm := r.ManualCm
		if r.kota != nil {
			cm = *r.kota // vodostaj na letvi izračuna servis, po nuli kakva je pri upisu
		}
		rd := &models.Reading{StationID: z.Letva.ID.String(), MeasuredAt: r.At, LevelCm: &cm, Jedinica: r.jedinica, Source: models.ReadingSourceManual,
			Origin: models.ReadingOriginPomocnik, Observer: z.Observer}
		if err := iz.Ocitanja.Create(ctx, k.Perms, rd); err != nil {
			return out, upitaZbog(err, "Očitanje %s nije upisano: %v. Prije njega upisano je %d. Reci korisniku što je upisano, a "+
				"ostalo neka provjeri.", r.At.In(models.Zagreb).Format("2. 1. 2006. 15:04"), err, len(out.Added))
		}
		out.Added = append(out.Added, r)
	}
	out.Note = fmt.Sprintf("Upisano je %d %s na letvi %s, izvor pomoćnik preko MCP-a.", len(out.Added),
		models.UzBrojHR(len(out.Added), "ručno očitanje", "ručna očitanja", "ručnih očitanja"), z.Letva.Name)
	if out.Skipped > 0 {
		out.Note += fmt.Sprintf(" %d je preskočeno jer je već bilo upisano.", out.Skipped)
	}
	return out, nil
}

// bezTocke: poruka greške bez točke na kraju, da se rečenica ne završi s dvije
func bezTocke(err error) string { return strings.TrimSuffix(err.Error(), ".") }
