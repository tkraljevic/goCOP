package bp16

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"

	"gocop/internal/ledger"
	"gocop/internal/models"
	"gocop/internal/repository"
)

// Što goCOP već zna, uvoz ne mijenja: obrisano ne vraća, ispravljeno ne
// prepisuje, a vodostaj letve koja za isti trenutak već ima očitanje ne
// upisuje drugi put. Ne vraća ni vodostaj uređaja označen kao kriv
// (kvarovi.go). Sve to samo broji i ispiše.

// Knjiga je knjiga verzija; po njoj uvoz zna što je u goCOP-u obrisano
type Knjiga interface {
	Latest(ctx context.Context, entity, entityID string) (*ledger.Version, error)
}

// obrisanoUKnjizi javlja je li zapis u goCOP-u obrisan: zadnja mu je verzija
// brisanje. Zapis kojeg u knjizi nema nije obrisan.
func obrisanoUKnjizi(ctx context.Context, knjiga Knjiga, entitet, oznaka string) (bool, error) {
	if knjiga == nil {
		return false, nil
	}
	v, err := knjiga.Latest(ctx, entitet, oznaka)
	if errors.Is(err, ledger.ErrNoVersion) {
		return false, nil
	}
	if err != nil {
		return false, fmt.Errorf("čitanje knjige verzija: %w", err)
	}
	return v.Archived, nil
}

// polje je jedan podatak zapisa kako stoji u BP16 i u goCOP-u
type polje struct{ naziv, bp16, gocop string }

// opisRazlike nabraja polja koja se razlikuju; prazan kad razlike nema
func opisRazlike(polja []polje) string {
	var out []string
	for _, p := range polja {
		if p.bp16 != p.gocop {
			out = append(out, fmt.Sprintf("%s BP16 %s, goCOP %s", p.naziv, iliCrtica(p.bp16), iliCrtica(p.gocop)))
		}
	}
	return strings.Join(out, "; ")
}

// drugacije su nazivi polja koja se razlikuju, za zapise s dugim tekstom
func drugacije(polja []polje) string {
	var out []string
	for _, p := range polja {
		if p.bp16 != p.gocop {
			out = append(out, p.naziv)
		}
	}
	return strings.Join(out, ", ")
}

// akoIma je dio sažetka koji se piše samo kad je broj veći od nule
func akoIma(tekst string, n int) string {
	if n == 0 {
		return ""
	}
	return fmt.Sprintf(tekst, n)
}

func iliCrtica(s string) string {
	if s == "" {
		return "–"
	}
	return s
}

func tekstBroja(n *int) string {
	if n == nil {
		return ""
	}
	return strconv.Itoa(*n)
}

// tekstTrenutka je „10. 5. 2025. 07:00” po našem vremenu
func tekstTrenutka(t time.Time) string { return t.In(models.Zagreb).Format("2. 1. 2006. 15:04") }

// tekstDana je „10. 5. 2025.” po našem vremenu
func tekstDana(t time.Time) string { return t.In(models.Zagreb).Format("2. 1. 2006.") }

// poljaOcitanja su podaci očitanja koje evidencija nosi, iz BP16 i iz goCOP-a
func poljaOcitanja(b, g *models.Reading) []polje {
	return []polje{
		{"vrijeme", tekstTrenutka(b.MeasuredAt), tekstTrenutka(g.MeasuredAt)},
		{"vodostaj", tekstBroja(b.LevelCm), tekstBroja(g.LevelCm)},
		{"drugi vodostaj", tekstBroja(b.Level2Cm), tekstBroja(g.Level2Cm)},
		{"stanje", b.StateLabel(), g.StateLabel()},
		{"zapornica", b.GateLabel(), g.GateLabel()},
		{"sati 1. agregata", tekstBroja(b.AgHours1), tekstBroja(g.AgHours1)},
		{"sati 2. agregata", tekstBroja(b.AgHours2), tekstBroja(g.AgHours2)},
		{"sati 3. agregata", tekstBroja(b.AgHours3), tekstBroja(g.AgHours3)},
		{"napomena", b.Note, g.Note},
	}
}

// trenutakLetve je letva i trenutak očitanja
type trenutakLetve struct {
	letva string
	kad   int64
}

// citajUvezeno čita što je iz BP16 već uvezeno, a što od toga obrisano. Stara
// evidencija za isti trenutak zna imati dva ista zapisa; kad je prvi uvezen
// pa obrisan, drugi ga ne smije vratiti.
func (u *uvozOcitanja) citajUvezeno() error {
	var err error
	if u.postojeca, err = u.deps.Readings.ExistingIDs(u.ctx, models.ReadingOriginBP16); err != nil {
		return err
	}
	obrisana, err := u.deps.Readings.ObrisanaPodrijetla(u.ctx, models.ReadingOriginBP16)
	u.obrisano = map[trenutakLetve][]models.Reading{}
	for _, rd := range obrisana {
		k := trenutakLetve{rd.StationID, rd.MeasuredAt.Unix()}
		u.obrisano[k] = append(u.obrisano[k], rd)
	}
	return err
}

// novo javlja treba li očitanje upisati i broji ono što ne treba: već
// uvezeno, obrisano u goCOP-u i ono za čiji trenutak letva već ima očitanje
func (u *uvozOcitanja) novo(rd *models.Reading, udjeli []udio) (bool, error) {
	if u.postojeca[rd.ID.String()] {
		u.rep.Skipped++
		for _, d := range udjeli {
			d.redak.Postoji++
		}
		return false, u.usporedi(*rd, udjeli)
	}
	obrisano, err := obrisanoUKnjizi(u.ctx, u.deps.Knjiga, repository.EntityReadings, rd.ID.String())
	if err != nil {
		return false, err
	}
	if obrisano {
		u.rep.Obrisano++
		for _, d := range udjeli {
			d.redak.Obrisano++
		}
		return false, nil
	}
	if rd.StructureID != "" {
		return u.slobodanObjekt(rd, udjeli)
	}
	return u.slobodnaLetva(rd, udjeli[0])
}

// usporedi zapiše po čemu se već uvezeno očitanje razlikuje od evidencije
func (u *uvozOcitanja) usporedi(rd models.Reading, udjeli []udio) error {
	g, err := u.deps.Readings.Get(u.ctx, rd.ID)
	if err != nil || g == nil {
		return err
	}
	naziv, kad := u.nazivOcitanja(&rd), tekstTrenutka(rd.MeasuredAt)
	err = u.zanemariBezMjesta(&rd, g, udjeli)
	if opis := opisRazlike(poljaOcitanja(&rd, g)); err == nil && opis != "" {
		u.rep.Razlike = append(u.rep.Razlike, naziv+", "+kad+": "+opis)
	}
	return err
}

// zanemariBezMjesta makne iz usporedbe vodostaj kojeg u goCOP-u nema zato
// što letve nema, što je za taj trenutak imala drugo očitanje ili je vodostaj
// ondje označen kao kriv: to nije razlika u podacima
func (u *uvozOcitanja) zanemariBezMjesta(rd, g *models.Reading, udjeli []udio) error {
	for _, d := range udjeli {
		cm, letva := d.vodostaj(rd), u.letvaOcitanja(rd, d.druga)
		if *cm == nil || *d.vodostaj(g) != nil {
			continue
		}
		m, err := u.naLetvi(letva, rd)
		if err != nil {
			return err
		}
		if letva == "" || m.imaDrugo() {
			*cm = nil
		}
	}
	return nil
}

// slobodnaLetva javlja da letva vodomjera za trenutak očitanja još nema
// očitanje
func (u *uvozOcitanja) slobodnaLetva(rd *models.Reading, d udio) (bool, error) {
	m, err := u.naLetvi(rd.StationID, rd)
	if err != nil || m.slobodno() {
		return true, err
	}
	u.neUpisuje(d, rd.MeasuredAt, rd.LevelCm, m)
	return false, nil
}

// slobodanObjekt makne s očitanja objekta vodostaj strane čija letva za taj
// trenutak već ima očitanje ili je označen kao kriv; stanje, zapornica i sati ostaju. Očitanje
// objekta koji je za isti trenutak već upisan u goCOP-u ne upisuje se. Javlja
// ima li se što upisati.
func (u *uvozOcitanja) slobodanObjekt(rd *models.Reading, udjeli []udio) (bool, error) {
	if upisan, err := u.objektUpisan(rd, udjeli); err != nil || upisan {
		return false, err
	}
	maknuto, greska := false, error(nil)
	for _, d := range udjeli {
		strana, err := u.makniZauzet(rd, d)
		maknuto, greska = maknuto || strana, errors.Join(greska, err)
	}
	return !maknuto || nosiPodatke(*rd), greska
}

// makniZauzet makne vodostaj jedne strane kad njezina letva za taj trenutak
// nije slobodna, i javlja je li ga maknuo
func (u *uvozOcitanja) makniZauzet(rd *models.Reading, d udio) (bool, error) {
	cm := d.vodostaj(rd)
	if *cm == nil {
		return false, nil
	}
	m, err := u.naLetvi(u.letvaOcitanja(rd, d.druga), rd)
	if err != nil || m.slobodno() {
		return false, err
	}
	u.neUpisuje(d, rd.MeasuredAt, *cm, m)
	*cm = nil
	return true, nil
}

// objektUpisan javlja ima li objekt za isti trenutak očitanje upisano u
// goCOP-u, mimo ovog uvoza
func (u *uvozOcitanja) objektUpisan(rd *models.Reading, udjeli []udio) (bool, error) {
	ranija, err := u.deps.Readings.List(u.ctx, repository.ReadingFilter{StructureID: rd.StructureID, From: rd.MeasuredAt, To: rd.MeasuredAt})
	if err != nil {
		return false, err
	}
	for _, r := range ranija {
		if r.Origin == models.ReadingOriginBP16 {
			continue
		}
		for _, d := range udjeli {
			u.istiTrenutak(d, rd.MeasuredAt, *d.vodostaj(rd), *d.vodostaj(&r))
		}
		return true, nil
	}
	return false, nil
}

// istiTrenutak broji vodostaj koji se ne upisuje jer letva za taj trenutak
// već ima očitanje, a drukčiju vrijednost i zapiše
func (u *uvozOcitanja) istiTrenutak(d udio, kad time.Time, bp16, ranije *int) {
	u.rep.IstiTrenutak++
	d.redak.IstiTrenutak++
	if opis := opisRazlike([]polje{{"vodostaj", tekstBroja(bp16), tekstBroja(ranije)}}); opis != "" {
		u.rep.RazlikeTrenutka = append(u.rep.RazlikeTrenutka, d.redak.Naziv+", "+tekstTrenutka(kad)+": "+opis)
	}
}

// naLetvi javlja što letva već ima za trenutak očitanja rd: očitanje u
// goCOP-u ili ranije u ovom uvozu, uvezeno očitanje koje je u goCOP-u
// obrisano ili oznaku da je vodostaj uređaja kriv.
// Za zapis s uređaja vrijedi i javno očitanje iz arhive (uArhivi).
func (u *uvozOcitanja) naLetvi(letva string, rd *models.Reading) (mjesto, error) {
	if letva == "" {
		return mjesto{}, nil
	}
	ranija, err := u.deps.Readings.List(u.ctx, repository.ReadingFilter{StationID: letva, From: rd.MeasuredAt, To: rd.MeasuredAt})
	if err != nil {
		return mjesto{}, err
	}
	ranija = append(ranija, u.zauzeto[trenutakLetve{letva, rd.MeasuredAt.Unix()}]...)
	for _, r := range ranija {
		if zauzima(&r, rd) {
			return mjesto{zauzeto: true, cm: r.LevelCm}, nil
		}
	}
	if uArhivi(letva, rd) {
		return mjesto{zauzeto: true, cm: rd.LevelCm}, nil
	}
	if slices.ContainsFunc(u.obrisano[trenutakLetve{letva, rd.MeasuredAt.Unix()}], func(r models.Reading) bool { return zauzima(&r, rd) }) {
		return mjesto{obrisano: true}, nil
	}
	krivo, err := u.krivoNaLetvi(letva, rd, ranija)
	return mjesto{krivo: krivo}, err
}

// zauzima javlja zauzima li ranije očitanje letve trenutak za očitanje rd.
// Ručno očitanje uz očitanje uređaja ostaje, jer se po njemu uređaj
// provjerava. Trenutak ne zauzima ni očitanje bez vodostaja kad ga rd ima.
func zauzima(ranije, rd *models.Reading) bool {
	if sUredjaja(ranije.Source) && !sUredjaja(rd.Source) {
		return false
	}
	return ranije.LevelCm != nil || !rd.HasLevel()
}

// sUredjaja javlja da očitanje nije upisao čovjek
func sUredjaja(izvor string) bool { return izvor != models.ReadingSourceManual }

// zauzmi pamti trenutke letava koje uvoz upisuje, da ih drugi zapis iste
// evidencije ne upiše opet. Zapis koji otpada zbog raspona ne zauzima ništa.
func (u *uvozOcitanja) zauzmi(rd models.Reading) {
	if _, upisati := models.OcistiOcitanje(&rd, u.kote[rd.StationID], time.Now()); !upisati {
		return
	}
	for _, druga := range []bool{false, true} {
		letva, cm := u.letvaOcitanja(&rd, druga), *udio{druga: druga}.vodostaj(&rd)
		if letva != "" && cm != nil {
			k := trenutakLetve{letva, rd.MeasuredAt.Unix()}
			u.zauzeto[k] = append(u.zauzeto[k], models.Reading{Source: rd.Source, LevelCm: cm})
		}
	}
}

// letvaOcitanja je letva na koju ide vodostaj očitanja: vodomjera ili jedne
// strane objekta; prazna kad je nema
func (u *uvozOcitanja) letvaOcitanja(rd *models.Reading, druga bool) string {
	st, objekt := u.objekti[rd.StructureID]
	switch {
	case !objekt && druga:
		return ""
	case !objekt:
		return rd.StationID
	case druga:
		return st.StationDownID
	}
	return st.StationID
}

// nazivOcitanja je naziv vodomjera ili objekta očitanja
func (u *uvozOcitanja) nazivOcitanja(rd *models.Reading) string {
	if st, objekt := u.objekti[rd.StructureID]; objekt {
		return st.Name
	}
	return u.nazivi[rd.StationID]
}

// nosiPodatke javlja ima li očitanje išta za upis; sama riječ „Telemetrija”
// u napomeni nije podatak
func nosiPodatke(rd models.Reading) bool {
	if sUredjaja(rd.Source) {
		rd.Note = ""
	}
	return rd.ImaSadrzaj() || rd.HasAgHours()
}

const (
	tekstObrisano = ", obrisano u goCOP-u %d"
	tekstRazlika  = ", uvezeno prije, a razlikuje se od BP16 %d"
	tekstDopuna   = ", uvezeno prije, a dobiva fotografije %d"
)

// opisPreskocenog je dio sažetka o obrisanom, istom trenutku, krivim
// vodostajima i razlikama; prazan kad ih nema
func (r Report) opisPreskocenog() string {
	return akoIma(tekstObrisano, r.Obrisano) + akoIma(", vodostaja za trenutak koji letva već ima %d", r.IstiTrenutak) +
		akoIma(", vodostaja uređaja koji su u goCOP-u označeni kao krivi %d", r.Krivo) +
		akoIma(tekstRazlika, len(r.Razlike))
}
