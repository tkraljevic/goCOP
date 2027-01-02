package peers

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"

	"gocop/internal/ledger"
)

// Tuđa brisanja koja brisanje kanala ne nalazi kao zadnju verziju zapisa
// (ostaviObrisano), a s njima bi se ipak vratilo obrisano:
//
//   - Zapis napisan ovdje drugi je čvor obrisao, pa pod istom oznakom
//     napisao nov. Kad tuđe verzije odu, zadnja ostaje stara verzija odavde.
//   - Zapis je nakon tuđeg brisanja ponovno napisan ovdje. Ostaje živ, ali
//     zapis koji se slaže iz cijele povijesti (UvijekObnovi) bez tog brisanja
//     opet skupi bilješke iz verzija prije njega.
//   - Drugi je čvor obrisao dnevnik u koji je ovdje nešto upisano
//     (VezeRoditelja). U knjizi tada o dnevniku ne ostane ništa, pa bi se
//     upis vratio bez njega.
//
// Brisanje se zato ponovi vlastitim spomenikom, strogo ispred tuđeg
// (ledger.ArchiveIzmedu): nikad nije noviji od onoga što je iza tuđeg
// brisanja napisano, ni ovdje ni na drugom računalu. Sadržaj mu je, kao i
// drugdje, samo ono što je napisano ovdje (spomenikZa), a spomenik dnevnika
// drugog čvora nosi samo oznaku iz upisa napisanog ovdje.

// brisanjeKanalaU je ono što svi koraci pripreme knjige trebaju: kanal,
// gornja granica oznake verzija (OznakeGranice), parametri upita s granicama
// oznake i vremena, postoji li članstvo s drugim ključem pod ovim imenom i
// upisuje li se ili samo broji
type brisanjeKanalaU struct {
	kanal, najvisa     string
	uGranicama         []any
	drugiKljuc, obrisi bool
}

// zapisa su parametri upita o jednom zapisu
func (k brisanjeKanalaU) zapisa(z zapisKnjige, jos ...any) []any {
	return append(append(slices.Clone(k.uGranicama), sql.Named("entitet", z.entitet), sql.Named("id", z.id)), jos...)
}

// ranijaTudjaBrisanja su tuđi spomenici u kanalu iza kojih stoji novija verzija istog
// zapisa, a zapis ima i verziju pod imenom ovog računala. Granice oznake i
// vremena iste su kao u tudjiSpomeniciVlastitih.
var ranijaTudjaBrisanja = `SELECT z.entity, z.entity_id, z.version_id FROM record_versions z
	WHERE z.channel = @kanal AND z.archived = 1 AND z.node_id <> @cvor
	  AND z.version_id GLOB @oblik AND z.version_id <= @najvisa AND ` + ledger.UvjetVremena("z.created_at") + `
	  AND EXISTS (SELECT 1 FROM record_versions o WHERE o.entity = z.entity AND o.entity_id = z.entity_id
	              AND +o.node_id = @cvor)
	  AND EXISTS (SELECT 1 FROM record_versions n WHERE n.entity = z.entity AND n.entity_id = z.entity_id
	              AND n.version_id > z.version_id AND n.version_id GLOB @oblik AND n.version_id <= @najvisa
	              AND ` + ledger.UvjetVremena("n.created_at") + `)
	ORDER BY z.entity, z.entity_id, z.version_id`

// zadnjaIspredBrisanja je zadnja verzija koja ostaje nakon brisanja kanala, a
// stoji ispred tuđeg brisanja @brisanje
var zadnjaIspredBrisanja = upitKojaOstaje(` AND version_id < @brisanje`)

// ponoviRanija ponovi vlastitim spomenicima tuđa brisanja koja nisu zadnja
// verzija zapisa i brisanja dnevnika s upisima odavde. tudji su zapisi kojima
// je tuđe brisanje zadnje; njih je već riješio ostaviObrisano.
func (s *Service) ponoviRanija(ctx context.Context, tx *sql.Tx, v *vlastitoKanala, tudji []zapisVerzija, k brisanjeKanalaU) error {
	spomenici, err := citajZapise(ctx, tx, ranijaTudjaBrisanja, k.uGranicama, true)
	if err != nil {
		return err
	}
	r := ranijaBrisanja{rijeseni: map[zapisKnjige]bool{}, iza: map[string]bool{}, vracaSe: map[zapisKnjige]bool{}}
	for _, z := range tudji {
		r.rijeseni[z.zapisKnjige] = true
	}
	for _, z := range spomenici {
		if r.rijeseni[z.zapisKnjige] {
			continue
		}
		if err := s.ponoviRanije(ctx, tx, v, &r, z, k); err != nil {
			return err
		}
	}
	r.zabiljeziNeponovljene(v)
	return s.ponoviBrisanjaRoditelja(ctx, tx, v, k)
}

// ranijaBrisanja pamti što je ponoviRanija već riješila: zapise kojima je
// zadnje tuđe brisanje, verzije iza kojih vlastiti spomenik već stoji (pri
// pregledu ga u knjizi nema) i zapise koji se zbog izostalog spomenika vraćaju
type ranijaBrisanja struct {
	rijeseni, vracaSe map[zapisKnjige]bool
	iza               map[string]bool
}

// zabiljeziNeponovljene bilježi zapise koji se vraćaju jer nijedno njihovo
// brisanje nije ponovljeno vlastitim spomenikom.
func (r *ranijaBrisanja) zabiljeziNeponovljene(v *vlastitoKanala) {
	for z := range r.vracaSe {
		if !v.spomenici[z] {
			v.zabiljeziPovrat(z)
		}
	}
}

// ponoviRanije ponovi jedno tuđe brisanje (z) iza kojeg je zapis ponovno
// napisan, ako bi se bez njega nešto vratilo
func (s *Service) ponoviRanije(ctx context.Context, tx *sql.Tx, v *vlastitoKanala, r *ranijaBrisanja, z zapisVerzija, k brisanjeKanalaU) error {
	if ledger.ImaPraviloPrethodne(z.entitet) {
		return s.ponoviRanijePoPravilu(ctx, tx, v, r, z, k)
	}
	nakon, obrisana, err := kojaOstaje(ctx, tx, zadnjaIspredBrisanja, z.zapisKnjige, k.zapisa(z.zapisKnjige, sql.Named("brisanje", z.verzija)))
	zadnja, _, errZadnje := kojaOstaje(ctx, tx, zadnjaKojaOstaje, z.zapisKnjige, k.zapisa(z.zapisKnjige))
	if err = errors.Join(err, errZadnje); err != nil || nakon == "" || obrisana || r.iza[nakon] {
		return err
	}
	ozivio := zadnja == nakon
	sp, err := s.spomenikRanijeg(ctx, tx, z, k.drugiKljuc, ozivio)
	if pisi := r.trebaSpomenik(v, z.zapisKnjige, sp, ozivio, err); !pisi {
		return err
	}
	r.iza[nakon] = true
	return s.upisiIspred(ctx, tx, v, z, sp, nakon, k)
}

// ponoviRanijePoPravilu za entitet s pravilom izbora (ledger.PostaviPrethodnu)
// ponovi vlastitim spomenikom tuđe brisanje z koje vrijedi i iza novijeg
// upisa programa, kad bi brisanje kanala inače vratilo zapis u život.
func (s *Service) ponoviRanijePoPravilu(ctx context.Context, tx *sql.Tx, v *vlastitoKanala, r *ranijaBrisanja, z zapisVerzija, k brisanjeKanalaU) error {
	ozivio, nakon, err := s.ozivioPoPravilu(ctx, tx, z, k)
	if err != nil || !ozivio {
		return err
	}
	sp, err := s.spomenikZaPravilo(ctx, tx, z, k.drugiKljuc)
	if pisi := r.trebaSpomenik(v, z.zapisKnjige, sp, true, err); !pisi {
		return err
	}
	return s.upisiIspred(ctx, tx, v, z, sp, nakon, k)
}

// ozivioPoPravilu javlja bi li zapis bez tuđih verzija kanala opet bio živ, a uz
// samo tuđi spomenik z ne bi, i vraća najveću oznaku verzije ispred z iza koje
// ide vlastiti spomenik. Tuđi upis iza spomenika zato se ne gleda: odlazi s
// kanalom, a broj otprije brisanja ne smije doći na njegovo mjesto.
func (s *Service) ozivioPoPravilu(ctx context.Context, tx *sql.Tx, z zapisVerzija, k brisanjeKanalaU) (bool, string, error) {
	povijest, err := s.rec.PovijestU(ctx, tx, z.entitet, z.id)
	if err != nil {
		return false, "", err
	}
	povijest = uGranicamaVerzije(povijest, k.najvisa)
	uzBrisanje := ledger.VazecaVerzija(z.entitet, s.ostaleNakonKanala(povijest, k.kanal, z.verzija))
	if uzBrisanje.VersionID != z.verzija {
		return false, "", nil
	}
	poslije := ledger.VazecaVerzija(z.entitet, s.ostaleNakonKanala(povijest, k.kanal, ""))
	if poslije.VersionID == "" || poslije.Archived {
		return false, "", nil
	}
	return true, prvaIspred(povijest, z.verzija), nil
}

// uGranicamaVerzije ostavlja samo verzije koje bi razmjena primila (ispravna
// oznaka do najvisa), kako verzija iz budućnosti ne bi utjecala na izbor.
func uGranicamaVerzije(povijest []ledger.Version, najvisa string) []ledger.Version {
	out := make([]ledger.Version, 0, len(povijest))
	for _, v := range povijest {
		if ledger.IspravnaOznaka(v.VersionID) && v.VersionID <= najvisa {
			out = append(out, v)
		}
	}
	return out
}

// ostaleNakonKanala vraća verzije iz povijesti koje ostaju nakon brisanja kanala, i
// uz njih verziju s oznakom uz (prazno: nijednu).
func (s *Service) ostaleNakonKanala(povijest []ledger.Version, kanal, uz string) []ledger.Version {
	cvor := s.rec.Cvor()
	out := make([]ledger.Version, 0, len(povijest))
	for _, v := range povijest {
		if v.NodeID == cvor || v.Channel != kanal || v.VersionID == uz {
			out = append(out, v)
		}
	}
	return out
}

// prvaIspred vraća najveću oznaku verzije iz povijesti (od najnovije prema
// najstarijoj) koja je strogo ispred brisanja; prazno kad takve nema.
func prvaIspred(povijest []ledger.Version, brisanje string) string {
	for _, v := range povijest {
		if v.VersionID < brisanje {
			return v.VersionID
		}
	}
	return ""
}

// spomenikZaPravilo slaže sadržaj vlastitog spomenika za zapis kojem je tuđe
// brisanje važeće i iza kasnijeg vlastitog upisa programa.
func (s *Service) spomenikZaPravilo(ctx context.Context, tx *sql.Tx, tudji zapisVerzija, drugiKljuc bool) (vlastitiSpomenik, error) {
	if s.strogiEntiteti[tudji.entitet] {
		return vlastitiSpomenik{}, nil
	}
	vlastite, err := s.rec.VlastiteZapisa(ctx, tx, tudji.entitet, tudji.id)
	if err != nil {
		return vlastitiSpomenik{}, err
	}
	nasa, ok := s.nasaZaSpomenik(vlastite, tudji.verzija, drugiKljuc)
	if !ok {
		return vlastitiSpomenik{}, nil
	}
	return s.spomenikIz(ctx, tx, tudji, nasa)
}

// nasaZaSpomenik bira zadnju vlastitu verziju nastalu ovdje, preferirajući
// onu ispred tuđeg brisanja.
func (s *Service) nasaZaSpomenik(vlastite []ledger.Vlastita, brisanje string, drugiKljuc bool) (ledger.Version, bool) {
	var zadnja ledger.Version
	for _, v := range vlastite {
		if !s.nastalaOvdje(v, drugiKljuc) {
			continue
		}
		if v.VersionID < brisanje {
			return v.Version, true
		}
		if zadnja.VersionID == "" {
			zadnja = v.Version
		}
	}
	return zadnja, zadnja.VersionID != ""
}

// trebaSpomenik zabilježi što biva sa zapisom z i javlja dobiva li vlastiti
// spomenik. ozivio: bez njega bi zapis opet bio živ.
func (r *ranijaBrisanja) trebaSpomenik(v *vlastitoKanala, z zapisKnjige, sp vlastitiSpomenik, ozivio bool, err error) bool {
	switch {
	case err != nil || sp.vracen:
		return false
	case len(sp.sadrzaj) == 0:
		if ozivio {
			r.vracaSe[z] = true
		}
		return false
	case ozivio:
		v.zabiljeziSpomenik(z, sp)
	default:
		v.drugih++
	}
	return true
}

// upisiIspred upiše vlastiti spomenik između verzije nakon i tuđeg brisanja z,
// a pri pregledu ništa
func (s *Service) upisiIspred(ctx context.Context, tx *sql.Tx, v *vlastitoKanala, z zapisVerzija, sp vlastitiSpomenik, nakon string, k brisanjeKanalaU) error {
	if !k.obrisi {
		return nil
	}
	_, err := s.rec.ArchiveIzmedu(ctx, tx, k.kanal, z.entitet, z.id, sp.sadrzaj, nakon, z.verzija)
	if err == nil {
		v.zapamtiStari(z.zapisKnjige, sp.stara)
	}
	return err
}

// spomenikRanijeg je sadržaj vlastitog spomenika za brisanje iza kojeg je
// zapis ponovno napisan: ozivio kad bi bez njega zapis opet bio živ
func (s *Service) spomenikRanijeg(ctx context.Context, tx *sql.Tx, tudji zapisVerzija, drugiKljuc, ozivio bool) (vlastitiSpomenik, error) {
	if ozivio {
		return s.spomenikZa(ctx, tx, tudji, drugiKljuc)
	}
	return s.spomenikPrijasnjeg(ctx, tx, tudji, drugiKljuc)
}

// spomenikPrijasnjeg je sadržaj vlastitog spomenika za ono što je ovdje
// napisano prije tuđeg brisanja, kad je zapis poslije opet napisan i ostaje
// živ. Treba samo entitetu koji se slaže iz cijele povijesti (UvijekObnovi).
func (s *Service) spomenikPrijasnjeg(ctx context.Context, tx *sql.Tx, tudji zapisVerzija, drugiKljuc bool) (sp vlastitiSpomenik, err error) {
	if s.strogiEntiteti[tudji.entitet] || !slices.Contains(s.prijavaBrisanja().UvijekObnovi, tudji.entitet) {
		return sp, nil
	}
	vlastite, err := s.rec.VlastiteZapisa(ctx, tx, tudji.entitet, tudji.id)
	if err != nil {
		return sp, err
	}
	i := slices.IndexFunc(vlastite, func(v ledger.Vlastita) bool {
		return v.VersionID < tudji.verzija && s.nastalaOvdje(v, drugiKljuc)
	})
	if i < 0 {
		return sp, nil
	}
	return s.spomenikIz(ctx, tx, tudji, vlastite[i].Version)
}

// kojaOstaje je oznaka verzije koju nađe upit (upitKojaOstaje) i je li ona
// brisanje; prazna kad takve nema
func kojaOstaje(ctx context.Context, tx *sql.Tx, upit string, z zapisKnjige, args []any) (oznaka string, obrisana bool, err error) {
	err = tx.QueryRowContext(ctx, upit, args...).Scan(&oznaka, &obrisana)
	if errors.Is(err, sql.ErrNoRows) {
		return "", false, nil
	}
	if err != nil {
		return "", false, fmt.Errorf("zadnja verzija zapisa %.80q/%.80q koja ostaje: %w", z.entitet, z.id, err)
	}
	return oznaka, obrisana, nil
}

// brisanjeRoditelja je zadnja verzija zapisa kad je to brisanje s drugog čvora
// u kanalu, a nakon brisanja kanala o zapisu u knjizi ne ostaje ništa
var brisanjeRoditelja = `SELECT z.entity, z.entity_id, z.version_id FROM record_versions z
	WHERE z.entity = @entitet AND z.entity_id = @id AND +z.channel = @kanal AND z.archived = 1 AND +z.node_id <> @cvor
	  AND z.version_id = (SELECT MAX(m.version_id) FROM record_versions m WHERE m.entity = @entitet AND m.entity_id = @id
	                      AND m.version_id GLOB @oblik AND m.version_id <= @najvisa AND ` + ledger.UvjetVremena("m.created_at") + `)
	  AND NOT EXISTS (SELECT 1 FROM record_versions o WHERE o.entity = @entitet AND o.entity_id = @id
	                  AND (+o.node_id = @cvor OR +o.channel <> @kanal))`

// ponoviBrisanjaRoditelja čuva brisanje dnevnika drugog čvora dok u kanalu
// ostaje živ upis napisan ovdje: bez toga bi se upis nakon ponovnog
// pokretanja vratio bez dnevnika
func (s *Service) ponoviBrisanjaRoditelja(ctx context.Context, tx *sql.Tx, v *vlastitoKanala, k brisanjeKanalaU) error {
	roditelji, err := s.roditeljiVlastiteDjece(ctx, tx, v.spomenici, k)
	if err != nil {
		return err
	}
	for _, r := range roditelji {
		brisanje, err := s.obrisanRoditelj(ctx, tx, r, k)
		if err == nil && brisanje.verzija != "" {
			v.drugih++
			err = s.upisiIspred(ctx, tx, v, brisanje, spomenikOznake(r.id), "", k)
		}
		if err != nil {
			return err
		}
	}
	return nil
}

// spomenikOznake je spomenik zapisa koji nije nastao ovdje: samo oznaka, koju
// nosi i upis napisan ovdje
func spomenikOznake(id string) vlastitiSpomenik {
	sadrzaj, _ := json.Marshal(map[string]string{"id": id}) // tekst se uvijek da zapisati
	return vlastitiSpomenik{sadrzaj: sadrzaj}
}

// obrisanRoditelj vraća tuđe brisanje roditelja r koje treba ponoviti, a
// prazno kad je roditelj na površini, kad ga nije obrisao drugi čvor, kad o
// njemu u knjizi ostaje nešto drugo i kad ga je obrisao noviji program
func (s *Service) obrisanRoditelj(ctx context.Context, tx *sql.Tx, r zapisKnjige, k brisanjeKanalaU) (z zapisVerzija, err error) {
	var naPovrsini bool
	err = tx.QueryRowContext(ctx, `SELECT EXISTS (SELECT 1 FROM `+r.entitet+` WHERE id = ?)`, r.id).Scan(&naPovrsini)
	if err != nil || naPovrsini || s.strogiEntiteti[r.entitet] {
		return z, err
	}
	brisanja, err := citajZapise(ctx, tx, brisanjeRoditelja, k.zapisa(r), true)
	if err != nil || len(brisanja) == 0 {
		return z, err
	}
	_, smije, err := s.poznatoBrisanje(ctx, tx, brisanja[0])
	if !smije {
		return z, err
	}
	return brisanja[0], err
}

// ziveVlastite su verzije u kanalu napisane pod imenom ovog računala koje su
// zadnje što o zapisu nakon brisanja kanala ostaje, a nisu brisanje. Popis
// entiteta ide u upit kao tekst.
func ziveVlastite(entiteti []string) string {
	navodi := make([]string, len(entiteti))
	for i, e := range entiteti {
		navodi[i] = "'" + strings.ReplaceAll(e, "'", "''") + "'"
	}
	return `SELECT r.entity, r.entity_id, r.payload FROM record_versions r
	WHERE r.node_id = @cvor AND r.channel = @kanal AND r.archived = 0 AND r.entity IN (` + strings.Join(navodi, ", ") + `)
	  AND r.version_id = (SELECT MAX(m.version_id) FROM record_versions m WHERE m.entity = r.entity AND m.entity_id = r.entity_id
	                      AND (+m.node_id = @cvor OR +m.channel <> @kanal)
	                      AND m.version_id GLOB @oblik AND m.version_id <= @najvisa AND ` + ledger.UvjetVremena("m.created_at") + `)
	ORDER BY r.entity, r.entity_id`
}

// roditeljiVlastiteDjece su roditelji živih zapisa napisanih ovdje (djece iz
// VezeRoditelja), svaki jednom, redom kojim djeca stoje u upitu. Dijete koje
// dobiva vlastiti spomenik (spomenici) ostaje obrisano, pa se ne gleda.
func (s *Service) roditeljiVlastiteDjece(ctx context.Context, tx *sql.Tx, spomenici map[zapisKnjige]bool, k brisanjeKanalaU) ([]zapisKnjige, error) {
	poDjetetu := s.vezePoDjetetu()
	if len(poDjetetu) == 0 {
		return nil, nil
	}
	rows, err := tx.QueryContext(ctx, ziveVlastite(slices.Sorted(maps.Keys(poDjetetu))), k.uGranicama...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []zapisKnjige
	for rows.Next() {
		var z zapisKnjige
		var sadrzaj []byte
		err = errors.Join(err, rows.Scan(&z.entitet, &z.id, &sadrzaj))
		if !spomenici[z] {
			out = dodajRoditelje(out, sadrzaj, poDjetetu[z.entitet])
		}
	}
	return out, errors.Join(err, rows.Err())
}

// vezePoDjetetu slaže prijavljene veze (VezeRoditelja) po entitetu djeteta
func (s *Service) vezePoDjetetu() map[string][]VezaRoditelja {
	out := map[string][]VezaRoditelja{}
	for _, v := range s.prijavaBrisanja().VezeRoditelja {
		out[v.Dijete] = append(out[v.Dijete], v)
	}
	return out
}

// dodajRoditelje doda roditelje iz sadržaja djeteta kojih u popisu još nema;
// sadržaj koji se ne da pročitati nema roditelja
func dodajRoditelje(popis []zapisKnjige, sadrzaj []byte, veze []VezaRoditelja) []zapisKnjige {
	var polja map[string]any
	if json.Unmarshal(sadrzaj, &polja) != nil {
		return popis
	}
	for _, v := range veze {
		id, _ := polja[v.Stupac].(string)
		r := zapisKnjige{entitet: v.Roditelj, id: id}
		if id != "" && !slices.Contains(popis, r) {
			popis = append(popis, r)
		}
	}
	return popis
}
