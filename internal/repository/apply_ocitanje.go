package repository

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"slices"
	"strings"
	"time"

	"gocop/internal/ledger"
	"gocop/internal/models"
)

// Obrisano, ispražnjeno ili izmijenjeno preuzeto očitanje ne smije vratiti ni
// pregaziti automatski ispravak programa s računala koje za odluku osobe još
// nije znalo. Svaki automatski upis programa nosi polje Program s vremenom
// upisa (Kad) i oznakom zadnje poznate odluke osobe (Iza), pa se na površinu
// iz povijesti u knjizi uvijek bira najnovija verzija nastala nad zadnjom
// odlukom osobe.

func init() {
	ledger.PostaviPrethodnu(EntityReadings, prethodnaVerzijaOcitanja)
}

// prethodnaVerzijaOcitanja bira važeću prethodnu verziju očitanja za provjere
// i spajanje nepoznatih polja u knjizi verzija.
func prethodnaVerzijaOcitanja(povijest []ledger.Version) ledger.Version {
	return VazecaVerzijaOcitanja(povijest)
}

// VazecaVerzijaOcitanja bira važeću verziju očitanja iz povijesti u knjizi
// (od najnovije prema najstarijoj), zanemarujući verzije s tuđom oznakom.
func VazecaVerzijaOcitanja(povijest []ledger.Version) ledger.Version {
	return ocitanjeNaPovrsini(sIstomOznakom(povijest))
}

// VazeceVerzijeOcitanja vraća za svako navedeno očitanje važeću verziju po
// istom pravilu kao površina (VazecaVerzijaOcitanja).
func VazeceVerzijeOcitanja(ctx context.Context, rec *ledger.Recorder, ids []string) (map[string]ledger.Version, error) {
	out := make(map[string]ledger.Version, len(ids))
	for _, id := range ids {
		povijest, err := rec.History(ctx, EntityReadings, id)
		if err != nil {
			return nil, err
		}
		if v := VazecaVerzijaOcitanja(povijest); v.VersionID != "" {
			out[id] = v
		}
	}
	return out, nil
}

// ocitanjeNaPovrsini bira važeću verziju očitanja iz povijesti od najnovije
// prema najstarijoj: najnoviju verziju nastalu nad zadnjom odlukom osobe.
func ocitanjeNaPovrsini(povijest []ledger.Version) ledger.Version {
	if len(povijest) == 0 {
		return ledger.Version{}
	}
	izabrana, zadnja := povijest[0], odlukaOsobe(povijest[0])
	for _, v := range povijest[1:] {
		if o := odlukaOsobe(v); o > zadnja {
			izabrana, zadnja = v, o
		}
	}
	return izabrana
}

// odlukaOsobe je oznaka odluke osobe na kojoj verzija stoji: sama verzija kad
// ju je upisala osoba, prazno za prvo preuzimanje, a uz upis programa odluka
// za koju je program znao.
func odlukaOsobe(v ledger.Version) string {
	var rd models.Reading
	if v.Archived || json.Unmarshal(v.Payload, &rd) != nil {
		return v.VersionID
	}
	if jeUpisPrograma(rd) {
		return rd.Program.Iza
	}
	if v.Supersedes == "" && rd.JePreuzeto() {
		return ""
	}
	return v.VersionID
}

// jeUpisPrograma javlja da verziju nosi automatski upis programa čiji je Kad
// jednak UpdatedAt te verzije; starije izdanje polje prenese, ali mu UpdatedAt
// više ne odgovara.
func jeUpisPrograma(rd models.Reading) bool {
	return rd.Program != nil && rd.Program.Kad.Equal(rd.UpdatedAt)
}

// ocitanjeVerzijaNaPovrsini javlja drži li verzija očitanja važeće stanje na
// površini (živo ili spomenik brisanja) ili je odluka osobe na koju se važeći
// upis programa poziva.
func ocitanjeVerzijaNaPovrsini(ctx context.Context, tx *sql.Tx, v ledger.Version) (bool, error) {
	povijest, err := povijestTx(ctx, tx, v.Entity, v.EntityID)
	if err != nil || len(povijest) == 0 {
		return false, err
	}
	izabrana := ocitanjeNaPovrsini(povijest)
	return izabrana.VersionID == v.VersionID || odlukaOsobe(izabrana) == v.VersionID, nil
}

// nepreuzetaPodrijetla su vrijednosti polja origin za koje models.Reading.JePreuzeto
// vraća false; SQL i brza provjera moraju ga pratiti točno.
var nepreuzetaPodrijetla = []string{
	"",
	models.ReadingOriginGoCOP,
	models.ReadingOriginBP16,
	models.ReadingOriginArchive,
	models.ReadingOriginPomocnik,
}

// programBezOdlukeSQL je SQL uvjet da payload očitanja nosi uobičajeni
// automatski upis programa bez prethodne odluke osobe (iza="") čiji se kad
// poklapa s updated_at na vrhu JSON objekta; svaki nesiguran oblik ide u Go.
func programBezOdlukeSQL(p string) string {
	k := `instr(` + p + `, '"program":{"kad":"')`
	kraj := `instr(substr(` + p + `, ` + k + ` + 18, 40), '"')`
	return `substr(` + p + `, 1, 1) = '{' AND instr(` + p + `, '\"') = 0 AND ` + k + ` > 0` +
		` AND instr(substr(` + p + `, 2, ` + k + ` - 2), '{') = 0 AND instr(substr(` + p + `, ` + k + ` + 11), '{') = 0` +
		` AND ` + kraj + ` > 1 AND substr(` + p + `, ` + k + ` + 17 + ` + kraj + `, 11) = '","iza":""}'` +
		` AND substr(` + p + `, ` + k + ` + 18, 4) GLOB '[0-9][0-9][0-9][0-9]'` +
		` AND instr(` + p + `, '"updated_at":"' || substr(` + p + `, ` + k + ` + 18, ` + kraj + `)) > 0`
}

// preuzetoBezOdlukeSQL je SQL uvjet da payload prve verzije očitanja nosi
// uobičajeno preuzeto očitanje (JePreuzeto) bez ugniježđenih objekata ni polja
// program; svaki nesiguran oblik ide u Go.
func preuzetoBezOdlukeSQL(p string) string {
	var b strings.Builder
	b.WriteString(`substr(` + p + `, 1, 1) = '{' AND instr(` + p + `, '\"') = 0 AND instr(substr(` + p + `, 2), '{') = 0` +
		` AND instr(` + p + `, '"program"') = 0 AND instr(` + p + `, '"source":"` + models.ReadingSourceImport + `"') > 0` +
		` AND instr(` + p + `, '"origin":"') > 0`)
	for _, pod := range nepreuzetaPodrijetla {
		b.WriteString(` AND instr(` + p + `, '"origin":"` + pod + `"') = 0`)
	}
	return b.String()
}

// uvjetOdlukeOcitanjaSQL je SQL uvjet za verzije očitanja koje mogu nositi
// odluku osobe ili upis programa s nepraznim iza; bez GROUP BY i bez
// json_valid/json_extract jer nesiguran oblik ide na punu provjeru u Go.
func uvjetOdlukeOcitanjaSQL(t string) string {
	p := t + `payload`
	return `(` + t + `archived = 1
		OR (` + t + `supersedes <> '' AND NOT (` + programBezOdlukeSQL(p) + `))
		OR (` + t + `supersedes = '' AND NOT (` + preuzetoBezOdlukeSQL(p) + `) AND NOT (` + programBezOdlukeSQL(p) + `)))`
}

// upitOdlukaOcitanja prolazi knjigu očitanja jednim slijednim čitanjem i vraća
// samo verzije koje mogu nositi odluku osobe ili upis programa s nepraznim iza.
// Vrijeme nastanka provjerava se u Go-u (ideNaPovrsinu) samo na vraćenim
// redcima, bez GLOB provjere nad stotinama tisuća preskočenih verzija.
var upitOdlukaOcitanja = `SELECT entity_id, version_id, COALESCE(supersedes, ''), node_id, archived, payload, created_at
	FROM record_versions
	WHERE +entity = '` + EntityReadings + `'
		AND ` + uvjetOdlukeOcitanjaSQL("")

// pracenjeOcitanja skuplja iz već pročitanih zadnjih verzija u
// zapisiSNeispravnima očitanja čiju povijest sažimanje mora provjeriti.
type pracenjeOcitanja struct {
	bezOdluke  map[string]string // entity_id -> zadnja verzija bez odluke osobe
	zaProvjeru map[string]bool   // entity_id -> upis programa s nepraznim iza
}

// zabiljezi razvrstava zadnju verziju očitanja bez suvišnog čitanja JSON-a.
func (p *pracenjeOcitanja) zabiljezi(v ledger.Version) {
	if v.Entity != EntityReadings || v.Archived {
		return
	}
	iza, odluceno := brzaOdlukaOcitanja(v)
	if !odluceno {
		iza = odlukaOsobe(v)
	}
	switch iza {
	case "":
		p.dodajBezOdluke(v.EntityID, v.VersionID)
	case v.VersionID:
	default:
		p.zaProvjeru[v.EntityID] = true
	}
}

// brzaOdlukaOcitanja prepoznaje uobičajene oblike verzije očitanja bez čitanja
// cijelog JSON zapisa; false znači da redak ide na puni odlukaOsobe.
func brzaOdlukaOcitanja(v ledger.Version) (string, bool) {
	if bytes.Contains(v.Payload, []byte(`"program"`)) {
		return "", jeBrziProgramBezOdluke(v.Payload)
	}
	if v.Supersedes != "" {
		return v.VersionID, true
	}
	return "", jeBrzoPreuzeto(v.Payload)
}

// dodajBezOdluke pamti najnoviju verziju očitanja koja ne nosi odluku osobe.
func (p *pracenjeOcitanja) dodajBezOdluke(id, versionID string) {
	if versionID > p.bezOdluke[id] {
		p.bezOdluke[id] = versionID
	}
}

// jeBrziProgramBezOdluke brzo prepoznaje u bajtovima JSON-a uobičajeni
// automatski upis programa bez prethodne odluke (iza="") čiji je kad jednak
// updated_at na vrhu JSON objekta; nesiguran oblik vraća false.
func jeBrziProgramBezOdluke(payload []byte) bool {
	kad, ok := kadProgramaBezOdluke(payload)
	if !ok {
		return false
	}
	var trazeno [64]byte
	n := copy(trazeno[:], `"updated_at":"`)
	n += copy(trazeno[n:], kad)
	trazeno[n] = '"'
	return bytes.Contains(payload, trazeno[:n+1])
}

// kadProgramaBezOdluke vadi valjani RFC3339Nano niz polja kad iz vršnog
// objekta "program":{"kad":"...","iza":""}; vraća false kad oblik nije siguran.
func kadProgramaBezOdluke(payload []byte) ([]byte, bool) {
	if !jeRavanObjekt(payload, 2) {
		return nil, false
	}
	const poc = `"program":{"kad":"`
	i := bytes.Index(payload, []byte(poc))
	if i < 0 {
		return nil, false
	}
	ostatak := payload[i+len(poc):]
	kraj := bytes.IndexByte(ostatak, '"')
	if kraj <= 0 || kraj > 40 || !bytes.HasPrefix(ostatak[kraj:], []byte(`","iza":""}`)) {
		return nil, false
	}
	if _, err := time.Parse(time.RFC3339Nano, string(ostatak[:kraj])); err != nil {
		return nil, false
	}
	return ostatak[:kraj], true
}

// jeBrzoPreuzeto brzo prepoznaje u bajtovima JSON-a uobičajeno prvo preuzeto
// očitanje po istom pravilu kao models.Reading.JePreuzeto; nesiguran oblik
// vraća false.
func jeBrzoPreuzeto(payload []byte) bool {
	if !jeRavanObjekt(payload, 1) ||
		!bytes.Contains(payload, []byte(`"source":"`+models.ReadingSourceImport+`"`)) ||
		!bytes.Contains(payload, []byte(`"origin":"`)) {
		return false
	}
	for _, pod := range nepreuzetaPodrijetla {
		if bytes.Contains(payload, []byte(`"origin":"`+pod+`"`)) {
			return false
		}
	}
	return true
}

// jeRavanObjekt javlja da JSON počinje s '{', nema navodnika s kosom crtom
// (pa tekst napomene ne može glumiti ključ) i sadrži točno zadan broj '{'.
func jeRavanObjekt(payload []byte, zagrada int) bool {
	return len(payload) > 1 && payload[0] == '{' &&
		!bytes.Contains(payload, []byte(`\"`)) &&
		bytes.Count(payload, []byte{'{'}) == zagrada
}

// dodajZaCuvanje dodaje u oznake očitanja koja sažimanje mora čuvati. Kad
// nijedno očitanje s više verzija nema na vrhu upis bez odluke osobe ni upis
// programa s nepraznim iza, dodatnog upita prema knjizi nema.
func (p *pracenjeOcitanja) dodajZaCuvanje(ctx context.Context, q citacRedaka, oznake map[string]bool) error {
	if len(p.bezOdluke) > 0 {
		if err := p.oznaceneOdlukom(ctx, q, oznake); err != nil {
			return err
		}
	}
	return p.provjeriZaCuvanje(ctx, q, oznake)
}

// provjeriZaCuvanje provjerava očitanja čiji se zadnji upis programa poziva na
// raniju odluku osobe i dodaje ih u oznake kad ta odluka postoji u povijesti.
func (p *pracenjeOcitanja) provjeriZaCuvanje(ctx context.Context, q citacRedaka, oznake map[string]bool) error {
	for id := range p.zaProvjeru {
		if oznake[id] {
			continue
		}
		cuvaj, err := cuvaSeOcitanje(ctx, q, id)
		if err != nil {
			return err
		}
		if cuvaj {
			oznake[id] = true
		}
	}
	return nil
}

// oznaceneOdlukom prolazi verzije s mogućom odlukom osobe i u oznake stavlja
// ona očitanja iz bezOdluke koja ispod vrha imaju stvarnu odluku osobe.
func (p *pracenjeOcitanja) oznaceneOdlukom(ctx context.Context, q citacRedaka, oznake map[string]bool) error {
	return citajRedove(ctx, q, upitOdlukaOcitanja, nil, func(rows *sql.Rows) error {
		v := ledger.Version{Entity: EntityReadings}
		var sadrzaj string
		if err := rows.Scan(&v.EntityID, &v.VersionID, &v.Supersedes, &v.NodeID, &v.Archived, &sadrzaj, &ledger.VrijemeIzBaze{T: &v.CreatedAt}); err != nil {
			return err
		}
		v.Payload = json.RawMessage(sadrzaj)
		if topID, ok := p.bezOdluke[v.EntityID]; ok && v.VersionID < topID && ideNaPovrsinu(v) && odlukaOsobe(v) != "" {
			oznake[v.EntityID] = true
		}
		return nil
	})
}

// cuvaSeOcitanje javlja treba li sažimanje sačuvati povijest očitanja id: kad
// važeća verzija nije zadnja u knjizi ili kad se zadnji upis programa poziva na
// odluku osobe koja postoji u povijesti.
func cuvaSeOcitanje(ctx context.Context, q citacRedaka, id string) (bool, error) {
	povijest, err := povijestOcitanjaQ(ctx, q, id)
	if err != nil || len(povijest) < 2 {
		return false, err
	}
	izabrana := ocitanjeNaPovrsini(povijest)
	if izabrana.VersionID != povijest[0].VersionID {
		return true, nil
	}
	iza := odlukaOsobe(izabrana)
	return iza != "" && iza != izabrana.VersionID &&
		slices.ContainsFunc(povijest, func(v ledger.Version) bool { return v.VersionID == iza }), nil
}

// povijestOcitanjaQ čita valjane verzije jednog očitanja iz baze ili
// transakcije, od najnovije prema najstarijoj.
func povijestOcitanjaQ(ctx context.Context, q citacRedaka, id string) ([]ledger.Version, error) {
	var out []ledger.Version
	err := citajRedove(ctx, q, `SELECT version_id, COALESCE(supersedes, ''), node_id, archived, payload, channel, schema_version, created_at
		FROM record_versions WHERE entity = ? AND entity_id = ? AND `+ledger.UvjetVremena("created_at")+`
		ORDER BY version_id DESC`, []any{EntityReadings, id}, func(rows *sql.Rows) error {
		v := ledger.Version{Entity: EntityReadings, EntityID: id}
		var sadrzaj string
		err := rows.Scan(&v.VersionID, &v.Supersedes, &v.NodeID, &v.Archived, &sadrzaj, &v.Channel, &v.SchemaVersion, &ledger.VrijemeIzBaze{T: &v.CreatedAt})
		v.Payload = json.RawMessage(sadrzaj)
		out = append(out, v)
		return err
	})
	return sIstomOznakom(out), err
}
