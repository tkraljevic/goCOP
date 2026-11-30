package prognoza

// Izdanje prognoze putuje razmjenom. Prognozu izdaje jedan čvor (uloga
// „izdaje prognozu”); svako njegovo izdanje ide u knjigu verzija kao zapis
// EntitetIzdanja s ključem sata izdanja, a ostali čvorovi ga upišu u svoju
// bazu prognoza kao da su ga sami izračunali. Uz izdanje idu tuđe prognoze
// koje je izdavač tada imao, a namješteni model (pojasi, ulazi, promašaji,
// modeli ispuštanja) ide zasebno, samo kad se promijeni.
//
// Sadržaj je u knjizi sažet (gzip) jer izdanje ima nekoliko tisuća
// vrijednosti, a stiže svaki sat; stara izdanja knjiga nakon dva tjedna
// prorijedi, a u bazi prognoza ostaju kao i dosad.

import (
	"bytes"
	"compress/gzip"
	"crypto/sha256"
	"database/sql"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"math"
	"slices"
	"strconv"
	"strings"
	"time"
)

// Entiteti prognoze u knjizi verzija
const (
	EntitetIzdanja = "prognoza_izdanje"
	EntitetModela  = "prognoza_model"
	// KljucModela je jedini zapis modela: svaka promjena je nova verzija
	KljucModela = "lanac"
)

// TudeUnatragSati je koliko sati tuđih prognoza ide uz izdanje: dovoljno da
// čvor koji je dan-dva bio isključen ne ostane bez usporedbe.
const TudeUnatragSati = 48

// Tablica su redci jedne tablice baze prognoza, kakvi jesu: stupci po imenu,
// pa izdanje novije inačice programa s dodatnim stupcem i dalje stiže.
type Tablica struct {
	Stupci []string `json:"s"`
	Redci  [][]any  `json:"r"`
}

// PaketIzdanja je jedno izdanje prognoze kako putuje razmjenom.
// Vrijednosti idu kao redci tablica, kako stoje u bazi izdavača.
type PaketIzdanja struct {
	Zapis  ZapisIzdanja `json:"zapis"`
	Izdane Tablica      `json:"izdane"`
	Dnevne Tablica      `json:"dnevne"`
	Izbor  Tablica      `json:"izbor"`
	Tude   Tablica      `json:"tude"`
	// Oborine su kiša koju je izdavač imao u bazi oborina: mjerenja
	// kišomjera i satna kiša Open-Meteo po točkama slivova, s prognozom,
	// a od 0.0.68 i snijeg na tlu tekuće sezone (TablicaSnijegaNaTlu).
	// Čvor koji ne izdaje prognozu kišu i snijeg ne preuzima, pa ih ima
	// odavde; stariji primatelj tablicu koju ne zna preskače. Jednom na
	// dan ide i sezona temperatura leda (TablicaTemperatureLeda).
	Oborine map[string]Tablica `json:"oborine,omitempty"`
}

// PaketModela je namješteni model izdavača.
type PaketModela struct {
	Tablice map[string]Tablica `json:"tablice"`
}

// tabliceModela su tablice namještenog modela, redom upisa. Zadnje su zapis
// modela po letvi (ZapisLetve) i primijenjene postavke modela (ZapisSnijega):
// putuju s ostalima, pa Ukloni na izdavaču briše redak i na primatelju.
// Stariji primatelj ih ne zna i preskače, a paket starijeg izdavača ih nema,
// pa primatelju ostaju (PrimiModel).
var tabliceModela = []string{"pojasi", "ulazi", "promasaji", "operateri", "operater", tablicaZapisa, tablicaPostavki}

// tablicaZapisa je tablica zapisa modela po letvi. Prazna ne ulazi u otisak
// modela, pa nadogradnja izdavača ne objavi model dok prvi zapis ne nastane;
// isto vrijedi i za praznu tablicu postavki.
const tablicaZapisa = "model_letve"

// Omotnica je sadržaj zapisa u knjizi: sažeti paket i ono što se o njemu
// vidi bez raspakiravanja.
type Omotnica struct {
	Izdano int64  `json:"izdano,omitempty"` // sat izdanja, UTC
	Cvor   string `json:"cvor,omitempty"`
	Otisak string `json:"otisak,omitempty"` // SHA-256 paketa modela, da se isti ne šalje dvaput
	Gz     string `json:"gz"`
}

// Zamotaj sažima paket u omotnicu.
func Zamotaj(o Omotnica, paket any) (Omotnica, error) {
	sirovo, err := json.Marshal(paket)
	if err != nil {
		return o, err
	}
	var b bytes.Buffer
	w, _ := gzip.NewWriterLevel(&b, gzip.BestCompression)
	if _, err := w.Write(sirovo); err != nil {
		return o, err
	}
	if err := w.Close(); err != nil {
		return o, err
	}
	o.Gz = base64.StdEncoding.EncodeToString(b.Bytes())
	return o, nil
}

// Odmotaj raspakira paket iz sadržaja zapisa u knjizi.
func Odmotaj(payload []byte, paket any) (Omotnica, error) {
	var o Omotnica
	if err := json.Unmarshal(payload, &o); err != nil {
		return o, err
	}
	z, err := base64.StdEncoding.DecodeString(o.Gz)
	if err != nil {
		return o, err
	}
	r, err := gzip.NewReader(bytes.NewReader(z))
	if err != nil {
		return o, err
	}
	sirovo, err := io.ReadAll(io.LimitReader(r, 256<<20))
	if err != nil {
		return o, err
	}
	d := json.NewDecoder(bytes.NewReader(sirovo))
	d.UseNumber()
	return o, d.Decode(paket)
}

// SastaviIzdanje slaže paket iz upravo zapisanog izdanja.
func SastaviIzdanje(db *sql.DB, ishod *Ishod) (PaketIzdanja, error) {
	var p PaketIzdanja
	z := ZapisIzdanja{Izdano: ishod.Sada, Verzija: ishod.Verzija, Kisa: ishod.Kisa, Upozorenja: ishod.Upozorenja}
	var nastalo int64
	var tude, izbor string
	if err := db.QueryRow(`SELECT nastalo, model, operateri, tude, izbor, cvor FROM izdanja WHERE izdano = ? AND verzija = ?`,
		ishod.Sada, ishod.Verzija).Scan(&nastalo, &z.Model, &z.Operat, &tude, &izbor, &z.Cvor); err != nil {
		return p, fmt.Errorf("zapis o izdanju: %w", err)
	}
	z.Nastalo = time.Unix(nastalo, 0)
	_ = json.Unmarshal([]byte(tude), &z.Tude)
	_ = json.Unmarshal([]byte(izbor), &z.Izbor)
	p.Zapis = z
	for _, t := range []struct {
		u   *Tablica
		sql string
		od  int64
	}{
		{&p.Izdane, izdaneIzdanjaSQL, ishod.Sada},
		{&p.Dnevne, `SELECT * FROM dnevne WHERE izdano = ?`, ishod.Sada},
		{&p.Izbor, `SELECT * FROM izbor WHERE izdano = ?`, ishod.Sada},
		{&p.Tude, `SELECT * FROM tude WHERE izdano > ?`, ishod.Sada - TudeUnatragSati},
	} {
		var err error
		if *t.u, err = citajTablicu(db, t.sql, t.od); err != nil {
			return p, err
		}
		zaokruzi(t.u)
	}
	return p, nil
}

// OborineUnatragSati je koliko kiše unatrag ide uz izdanje. Izdanje izlazi
// svaki sat, a izvor zna dopuniti i dan unatrag (dnevni zbroj DHMZ-a), pa je
// 48 sati dovoljno da čvor koji prima sva izdanja nema rupa.
const OborineUnatragSati = 48

// TablicaSnijegaNaTlu je snijeg na tlu (SNOWGRID) po točki i danu u bazi
// oborina. Preuzima ga samo čvor koji izdaje prognozu, a tekuću sezonu šalje
// uz izdanje; povijest ide paketima arhive.
const TablicaSnijegaNaTlu = "snijeg_na_tlu"

// SnijegUnatragDana je koliko dana snijega na tlu ide uz izdanje i kad je
// sezona tek počela (1. 8.): dovoljno za trend i dane koje izvor naknadno
// ispravlja.
const SnijegUnatragDana = 14

// SastaviOborine čita kišu iz baze oborina za izdanje u satu sada, a uz nju
// snijeg na tlu od početka sezone, kad ga baza ima.
func SastaviOborine(ob *sql.DB, sada int64) (map[string]Tablica, error) {
	danas := sada / 24
	upiti := map[string]struct {
		sql string
		od  int64
	}{
		"izmjerene": {`SELECT * FROM izmjerene WHERE kraj > ?`, (sada - OborineUnatragSati) * 3600},
		"satne":     {`SELECT * FROM satne WHERE sat > ?`, sada - OborineUnatragSati},
	}
	if imaTablicu(ob, TablicaSnijegaNaTlu) {
		upiti[TablicaSnijegaNaTlu] = struct {
			sql string
			od  int64
		}{`SELECT kisomjer, dan, swe FROM ` + TablicaSnijegaNaTlu + ` WHERE dan >= ?`, min(PocetakSezone(danas), danas-SnijegUnatragDana)}
	}
	out := map[string]Tablica{}
	for ime, upit := range upiti {
		t, err := citajTablicu(ob, upit.sql, upit.od)
		if err != nil {
			return nil, fmt.Errorf("oborine %s: %w", ime, err)
		}
		zaokruzi(&t)
		out[ime] = t
	}
	return out, nil
}

// TablicaTemperatureLeda je ključ u kiši izdanja pod kojim jednom na dan
// ide cijela sezona izmjerenih temperatura točaka leda, od početka čitanja
// do OborineUnatragSati prije izdanja (noviji sati idu u „satne”). Čvor koji
// je počeo primati usred zime tako dobije zbroj hladnih dana od početka.
// Stariji primatelj ključ ne zna i preskače ga.
const TablicaTemperatureLeda = "temperature_leda"

// SastaviTemperatureLeda čita izmjerene sate točaka čija šifra počinje s
// prefiks, od sata od do OborineUnatragSati prije sata sada.
func SastaviTemperatureLeda(ob *sql.DB, prefiks string, od, sada int64) (Tablica, error) {
	t, err := citajTablicu(ob, `SELECT * FROM satne WHERE kisomjer LIKE ? AND prognoza = 0 AND sat >= ? AND sat <= ?`,
		prefiks+"%", od, sada-OborineUnatragSati)
	if err != nil {
		return t, fmt.Errorf("temperature za led: %w", err)
	}
	zaokruzi(&t)
	return t, nil
}

// upisiTemperatureLeda upisuje sezonu temperatura leda u satne: sat koji
// primatelj nema dodaje se, sat koji ima samo kao prognozu zamjenjuje se
// izmjerenim, a izmjereni sat ostaje kakav jest.
func upisiTemperatureLeda(tx *sql.Tx, t Tablica) error {
	return upisiTablicuUz(tx, "satne", t, "", func(stupci []string) string {
		var set []string
		for _, s := range stupci {
			if s != "kisomjer" && s != "sat" {
				set = append(set, s+" = excluded."+s)
			}
		}
		if len(set) == 0 {
			return " ON CONFLICT(kisomjer, sat) DO NOTHING"
		}
		return " ON CONFLICT(kisomjer, sat) DO UPDATE SET " + strings.Join(set, ", ") + " WHERE satne.prognoza <> 0"
	})
}

// imaTablicu javlja ima li baza tablicu s tim imenom.
func imaTablicu(db interface {
	QueryRow(string, ...any) *sql.Row
}, ime string) bool {
	var n int
	return db.QueryRow(`SELECT count(*) FROM sqlite_master WHERE type = 'table' AND name = ?`, ime).Scan(&n) == nil && n > 0
}

// PrimiOborine upisuje kišu i snijeg na tlu iz izdanja; novije prepisuje
// starije, kao kad je izvor sam dopuni. Tablicu koje baza oborina nema
// preskače. Sezona temperatura leda samo dopunjuje (upisiTemperatureLeda).
func PrimiOborine(ob *sql.DB, t map[string]Tablica) error {
	if ob == nil || len(t) == 0 {
		return nil
	}
	tx, err := ob.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	for _, ime := range tabliceKise(tx) {
		if err := upisiTablicu(tx, ime, t[ime], "OR REPLACE"); err != nil {
			return fmt.Errorf("oborine %s: %w", ime, err)
		}
	}
	if err := upisiTemperatureLeda(tx, t[TablicaTemperatureLeda]); err != nil {
		return fmt.Errorf("oborine %s: %w", TablicaTemperatureLeda, err)
	}
	return tx.Commit()
}

// tabliceKise su tablice baze oborina koje se primaju uz izdanje; snijeg na
// tlu samo kad ga baza ima.
func tabliceKise(tx *sql.Tx) []string {
	imena := []string{"izmjerene", "satne"}
	if imaTablicu(tx, TablicaSnijegaNaTlu) {
		imena = append(imena, TablicaSnijegaNaTlu)
	}
	return imena
}

// ImaSnijegaNaTlu javlja nosi li kiša izdanja snijeg na tlu.
func ImaSnijegaNaTlu(t map[string]Tablica) bool {
	return len(t[TablicaSnijegaNaTlu].Redci) > 0
}

// ImaIzdanjeIzKnjige javlja je li izdanje s tom verzijom knjige već upisano.
func ImaIzdanjeIzKnjige(db *sql.DB, knjiga string) bool {
	var n int
	return db.QueryRow(`SELECT count(*) FROM izdanja WHERE knjiga = ?`, knjiga).Scan(&n) == nil && n > 0
}

// PrimiIzdanje upisuje izdanje drugog čvora u bazu prognoza. knjiga je
// verzija zapisa u knjizi: isto izdanje primljeno drugi put se preskače.
// Vraća je li išta upisano.
func PrimiIzdanje(db *sql.DB, knjiga string, p PaketIzdanja) (bool, error) {
	if ImaIzdanjeIzKnjige(db, knjiga) {
		return false, nil
	}
	if err := primiTude(db, p); err != nil {
		return false, fmt.Errorf("tuđe prognoze: %w", err)
	}
	// Isti sat izdan iznova: staro izdanje seli među ranije, kao kod izdavača.
	if err := ObrisiIzdanje(db, p.Zapis.Izdano); err != nil {
		return false, err
	}
	tx, err := db.Begin()
	if err != nil {
		return false, err
	}
	defer tx.Rollback()
	for ime, t := range map[string]Tablica{"izdane": p.Izdane, "dnevne": p.Dnevne, "izbor": p.Izbor} {
		if err := upisiTablicu(tx, ime, t, "OR REPLACE"); err != nil {
			return false, fmt.Errorf("%s: %w", ime, err)
		}
	}
	if err := tx.Commit(); err != nil {
		return false, err
	}
	z := p.Zapis
	z.Knjiga = knjiga
	if _, err := SpremiZapisIzdanja(db, z); err != nil {
		return false, err
	}
	return true, nil
}

// primiTude upiše tuđe prognoze iz paketa. Paket nosi cijela tuđa izdanja
// zadnjih TudeUnatragSati kakva ih izdavač ima, i s ispravcima kad je neko
// izdanje pročitao iznova (SpremiTude). Najnovije naše izdanje zato
// zamijeni retke istih tuđih izdanja; starije koje stigne kasno samo
// dopunjuje, da ne vrati staro stanje.
func primiTude(db *sql.DB, p PaketIzdanja) error {
	if len(p.Tude.Redci) == 0 {
		return nil
	}
	tx, err := db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	nacin, err := zamjenaTudih(tx, p)
	if err != nil {
		return err
	}
	if err := upisiTablicu(tx, "tude", p.Tude, nacin); err != nil {
		return err
	}
	return tx.Commit()
}

// zamjenaTudih vrati kako se upisuju tuđe prognoze paketa: kad je paket
// najnovije naše izdanje (kao ZadnjeIzdanje), obriše tuđa izdanja koja nosi
// i vrati „OR REPLACE”, a za starije „OR IGNORE”.
func zamjenaTudih(tx *sql.Tx, p PaketIzdanja) (string, error) {
	var zadnje sql.NullInt64
	if err := tx.QueryRow(zadnjeIzdanjeSQL).Scan(&zadnje); err != nil {
		return "", err
	}
	if zadnje.Valid && p.Zapis.Izdano < zadnje.Int64 {
		return "OR IGNORE", nil
	}
	return "OR REPLACE", obrisiTudaIzdanja(tx, p.Tude)
}

// obrisiTudaIzdanja obriše retke tuđih izdanja (izvor, letva, izdano) koja
// tablica nosi. Tablica bez tih stupaca ne briše ništa, a njezin upis javi
// grešku (upisiTablicu).
func obrisiTudaIzdanja(tx *sql.Tx, t Tablica) error {
	kljuc := []int{slices.Index(t.Stupci, "izvor"), slices.Index(t.Stupci, "letva"), slices.Index(t.Stupci, "izdano")}
	if slices.Contains(kljuc, -1) {
		return nil
	}
	obrisano := map[[3]any]bool{}
	for _, red := range t.Redci {
		if len(red) != len(t.Stupci) {
			continue // upisiTablicu ga odbije
		}
		k := [3]any{red[kljuc[0]], red[kljuc[1]], vrijednost(red[kljuc[2]])}
		if obrisano[k] {
			continue
		}
		obrisano[k] = true
		if _, err := tx.Exec(`DELETE FROM tude WHERE izvor = ? AND letva = ? AND izdano = ?`, k[0], k[1], k[2]); err != nil {
			return err
		}
	}
	return nil
}

// SastaviModel slaže namješteni model i njegov otisak.
func SastaviModel(db *sql.DB) (PaketModela, string, error) {
	p := PaketModela{Tablice: map[string]Tablica{}}
	h := sha256.New()
	for _, ime := range tabliceModela {
		t, err := citajTablicu(db, `SELECT * FROM `+ime+` ORDER BY 1, 2, 3`)
		if err != nil {
			return p, "", fmt.Errorf("%s: %w", ime, err)
		}
		p.Tablice[ime] = t
		if (ime == tablicaZapisa || ime == tablicaPostavki) && len(t.Redci) == 0 {
			continue
		}
		b, _ := json.Marshal(t)
		h.Write([]byte(ime))
		h.Write(b)
	}
	return p, hex.EncodeToString(h.Sum(nil)), nil
}

// PrimiModel zamjenjuje namješteni model modelom izdavača.
func PrimiModel(db *sql.DB, p PaketModela) error {
	tx, err := db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	for _, ime := range tabliceModela {
		t, ima := p.Tablice[ime]
		if !ima {
			continue
		}
		if _, err := tx.Exec(`DELETE FROM ` + ime); err != nil {
			return err
		}
		if err := upisiTablicu(tx, ime, t, ""); err != nil {
			return fmt.Errorf("%s: %w", ime, err)
		}
	}
	return tx.Commit()
}

// ZadnjiIzdavac kaže koji je čvor izdao zadnje izdanje i je li ono stiglo
// razmjenom.
func ZadnjiIzdavac(db *sql.DB) (cvor string, primljeno bool, err error) {
	var knjiga string
	err = db.QueryRow(`SELECT cvor, knjiga FROM izdanja ORDER BY izdano DESC, verzija DESC LIMIT 1`).Scan(&cvor, &knjiga)
	if err == sql.ErrNoRows {
		return "", false, nil
	}
	return cvor, knjiga != "", err
}

// ZadnjaKisa vraća kišu po međuslivovima kakvu je imalo zadnje izdanje, u
// obliku OborineOkoSada (ključ OborinaKljuc, dan 0 su 24 sata do izdanja).
// Čvor koji ne izdaje prognozu kišu ne preuzima, pa je ima samo odavde.
func ZadnjaKisa(db *sql.DB) (map[string]DnevniNiz, int64, error) {
	var izdano, verzija int64
	err := db.QueryRow(`SELECT izdano, verzija FROM kisa_izdanja ORDER BY izdano DESC, verzija DESC LIMIT 1`).Scan(&izdano, &verzija)
	if err == sql.ErrNoRows {
		return nil, 0, nil
	}
	if err != nil {
		return nil, 0, err
	}
	out, err := kisaVerzije(db, izdano, verzija)
	if err != nil {
		return nil, 0, err
	}
	return out, izdano, nil
}

// KisaIzdanja vraća kišu po međuslivovima kakvu je imala zadnja verzija
// izdanja zadanog sata, u obliku kao ZadnjaKisa; prazna je kad je uz izdanje
// nema (izdanje starije od zapisa kiše ili bez dnevnog modela). Verzija je
// zadnja u zapisu o izdanjima, ne zadnja s kišom: sat izdan iznova bez kiše
// nema kiše starije verzije.
func KisaIzdanja(db *sql.DB, izdano int64) (map[string]DnevniNiz, error) {
	var verzija sql.NullInt64
	if err := db.QueryRow(`SELECT max(verzija) FROM izdanja WHERE izdano = ?`, izdano).Scan(&verzija); err != nil {
		return nil, err
	}
	return kisaVerzije(db, izdano, verzija.Int64)
}

// kisaVerzije čita kišu jedne verzije izdanja, po slivu i danu.
func kisaVerzije(db *sql.DB, izdano, verzija int64) (map[string]DnevniNiz, error) {
	r, err := db.Query(`SELECT sliv, dan, mm FROM kisa_izdanja WHERE izdano = ? AND verzija = ?`, izdano, verzija)
	if err != nil {
		return nil, err
	}
	defer r.Close()
	out := map[string]DnevniNiz{}
	for r.Next() {
		var sliv string
		var dan int64
		var mm float64
		if err := r.Scan(&sliv, &dan, &mm); err != nil {
			return nil, err
		}
		if out[sliv] == nil {
			out[sliv] = DnevniNiz{}
		}
		out[sliv][dan] = mm
	}
	return out, r.Err()
}

// zaokruzi skraćuje realne brojeve na tisućinku: vodostaj u cm i protok u
// m³/s ne trebaju više, a znamenke iza toga su polovica veličine izdanja.
func zaokruzi(t *Tablica) {
	for _, red := range t.Redci {
		for i, v := range red {
			if f, ok := v.(float64); ok {
				red[i] = math.Round(f*1000) / 1000
			}
		}
	}
}

func citajTablicu(db *sql.DB, upit string, args ...any) (Tablica, error) {
	r, err := db.Query(upit, args...)
	if err != nil {
		return Tablica{}, err
	}
	defer r.Close()
	stupci, err := r.Columns()
	if err != nil {
		return Tablica{}, err
	}
	t := Tablica{Stupci: stupci}
	for r.Next() {
		red := make([]any, len(stupci))
		ptr := make([]any, len(stupci))
		for i := range red {
			ptr[i] = &red[i]
		}
		if err := r.Scan(ptr...); err != nil {
			return Tablica{}, err
		}
		for i, v := range red {
			if b, ok := v.([]byte); ok {
				red[i] = string(b)
			}
		}
		t.Redci = append(t.Redci, red)
	}
	return t, r.Err()
}

// upisiTablicu upisuje retke; stupce kojih ova baza nema preskače, da
// izdanje novije inačice programa ne zapne na starijoj.
func upisiTablicu(tx *sql.Tx, ime string, t Tablica, nacin string) error {
	return upisiTablicuUz(tx, ime, t, nacin, nil)
}

// upisiTablicuUz je upisiTablicu kojoj naSukob dopiše „ON CONFLICT …” za
// stupce koji se upisuju; nil znači bez toga.
func upisiTablicuUz(tx *sql.Tx, ime string, t Tablica, nacin string, naSukob func(stupci []string) string) error {
	if len(t.Redci) == 0 {
		return nil
	}
	stupci, indeksi, err := stupciZaUpis(tx, ime, t.Stupci)
	if err != nil {
		return err
	}
	upit := `INSERT ` + nacin + ` INTO ` + ime + ` (` + strings.Join(stupci, ", ") + `) VALUES (?` + strings.Repeat(", ?", len(stupci)-1) + `)`
	if naSukob != nil {
		upit += naSukob(stupci)
	}
	return upisiRetke(tx, upit, t, indeksi)
}

// postojeciStupci su stupci tablice u ovoj bazi; bez tablice nijedan.
func postojeciStupci(tx *sql.Tx, ime string) map[string]bool {
	var imena sql.NullString
	_ = tx.QueryRow(`SELECT group_concat(name, ',') FROM pragma_table_info(?)`, ime).Scan(&imena) // bez tablice nema stupaca, pa upis javi grešku
	postoje := map[string]bool{}
	for _, s := range strings.Split(imena.String, ",") {
		postoje[s] = true
	}
	return postoje
}

// stupciZaUpis su stupci paketa koje ova baza ima, s mjestom u retku.
func stupciZaUpis(tx *sql.Tx, ime string, svi []string) (stupci []string, indeksi []int, err error) {
	postoje := postojeciStupci(tx, ime)
	for i, s := range svi {
		if postoje[s] {
			stupci = append(stupci, s)
			indeksi = append(indeksi, i)
		}
	}
	if len(stupci) == 0 {
		return nil, nil, fmt.Errorf("nijedan stupac ne postoji")
	}
	return stupci, indeksi, nil
}

// upisiRetke upisuje retke tablice upitom, vrijednosti s mjesta indeksi.
func upisiRetke(tx *sql.Tx, upit string, t Tablica, indeksi []int) error {
	stmt, err := tx.Prepare(upit)
	if err != nil {
		return err
	}
	defer stmt.Close()
	args := make([]any, len(indeksi))
	for _, red := range t.Redci {
		if len(red) != len(t.Stupci) {
			return fmt.Errorf("redak s %d vrijednosti za %d stupaca", len(red), len(t.Stupci))
		}
		for j, i := range indeksi {
			args[j] = vrijednost(red[i])
		}
		if _, err := stmt.Exec(args...); err != nil {
			return err
		}
	}
	return nil
}

// vrijednost vraća broj iz JSON-a kao cijeli ili realni broj
func vrijednost(v any) any {
	n, ok := v.(json.Number)
	if !ok {
		return v
	}
	if i, err := strconv.ParseInt(string(n), 10, 64); err == nil {
		return i
	}
	f, _ := n.Float64()
	return f
}

// OpisIzdanja je izdanje u bazi: za koji sat, kad je nastalo, koji ga je
// čvor izdao, je li stiglo razmjenom, koja je to verzija sata i kad je bio
// namješten satni lanac s kojim je računato.
type OpisIzdanja struct {
	Izdano    time.Time
	Nastalo   time.Time
	Cvor      string
	Primljeno bool
	Verzija   int    // veća od 1 kad je sat izdan iznova; opisuje se zadnja
	Model     string // kad su namješteni pojasi lanca (RFC 3339); prazno kad se ne zna
}

// OpisZadnjegIzdanja opisuje zadnje izdanje; ok je false dok izdanja nema.
func OpisZadnjegIzdanja(db *sql.DB) (OpisIzdanja, bool) {
	if db == nil {
		return OpisIzdanja{}, false
	}
	return opisIzdanja(db.QueryRow(`SELECT izdano, verzija, nastalo, cvor, knjiga, model FROM izdanja
		ORDER BY izdano DESC, verzija DESC LIMIT 1`))
}

// OpisIzdanjaZa opisuje zadnju verziju izdanja zadanog sata; ok je false kad
// za taj sat zapisa nema (izdanje starije od zapisa o izdanjima ili sat bez
// izdanja).
func OpisIzdanjaZa(db *sql.DB, izdano int64) (OpisIzdanja, bool) {
	if db == nil {
		return OpisIzdanja{}, false
	}
	return opisIzdanja(db.QueryRow(`SELECT izdano, verzija, nastalo, cvor, knjiga, model FROM izdanja
		WHERE izdano = ? ORDER BY verzija DESC LIMIT 1`, izdano))
}

// opisIzdanja čita jedan redak zapisa o izdanju.
func opisIzdanja(r *sql.Row) (OpisIzdanja, bool) {
	var o OpisIzdanja
	var izdano, nastalo int64
	var knjiga string
	if r.Scan(&izdano, &o.Verzija, &nastalo, &o.Cvor, &knjiga, &o.Model) != nil {
		return OpisIzdanja{}, false
	}
	o.Izdano, o.Nastalo, o.Primljeno = time.Unix(izdano*3600, 0), time.Unix(nastalo, 0), knjiga != ""
	return o, true
}
