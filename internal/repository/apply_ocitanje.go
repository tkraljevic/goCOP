package repository

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"slices"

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
	return ocitanjeNaPovrsini(sIstomOznakom(povijest))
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

// ocitanjeVerzijaNaPovrsini javlja prikazuje li se verzija očitanja na
// površini prema istom pravilu kao ocitanjeNaPovrsini, ili je zadnja odluka
// osobe na koju se prikazani upis programa poziva.
func ocitanjeVerzijaNaPovrsini(ctx context.Context, tx *sql.Tx, v ledger.Version) (bool, error) {
	povijest, err := povijestTx(ctx, tx, v.Entity, v.EntityID)
	if err != nil || len(povijest) == 0 {
		return false, err
	}
	izabrana := ocitanjeNaPovrsini(povijest)
	if izabrana.Archived {
		return false, nil
	}
	return izabrana.VersionID == v.VersionID || odlukaOsobe(izabrana) == v.VersionID, nil
}

// programBezOdlukeSQL je SQL uvjet da payload očitanja nosi automatski upis
// programa bez prethodne odluke osobe (iza="") čiji se kad poklapa s
// updated_at u istom JSON zapisu; lažni promašaj je bezopasan jer redak tada
// provjeri Go.
func programBezOdlukeSQL(p string) string {
	k := `instr(` + p + `, '"kad":"')`
	return `instr(` + p + `, '"iza":""') > 0 AND ` + k + ` > 0
		AND instr(` + p + `, '"updated_at":"' || substr(` + p + `, ` + k + ` + 7, instr(substr(` + p + `, ` + k + ` + 7, 40), '"'))) > 0`
}

// uvjetOdlukeOcitanjaSQL je SQL uvjet za verzije očitanja koje mogu nositi
// odluku osobe ili upis programa s nepraznim iza; bez GROUP BY i bez
// json_valid/json_extract jer nečitljivi JSON ionako ne ide na površinu
// (sIstomOznakom).
func uvjetOdlukeOcitanjaSQL(t string) string {
	p := t + `payload`
	return `(` + t + `archived = 1
		OR (` + t + `supersedes <> '' AND NOT (instr(` + p + `, '"program":') > 0 AND ` + programBezOdlukeSQL(p) + `))
		OR (` + t + `supersedes = '' AND instr(` + p + `, '"source":"` + models.ReadingSourceImport + `"') = 0))`
}

// upitOdlukaOcitanja prolazi knjigu očitanja jednim slijednim čitanjem i vraća
// samo verzije koje mogu nositi odluku osobe ili upis programa s nepraznim iza.
// Vrijeme nastanka provjerava se u Go-u (ideNaPovrsinu) samo na vraćenim
// redcima, bez GLOB provjere nad stotinama tisuća preskočenih verzija.
var upitOdlukaOcitanja = `SELECT entity_id, version_id, COALESCE(supersedes, ''), node_id, archived, payload, created_at
	FROM record_versions
	WHERE +entity = '` + EntityReadings + `'
		AND ` + uvjetOdlukeOcitanjaSQL("")

// upitKandidataSazimanjaOcitanja nalazi iz knjige verzija očitanja čiju
// povijest sažimanje treba provjeriti jer na površini možda ne stoji zadnja
// verzija ili zadnji upis programa upućuje na stariju odluku osobe.
var upitKandidataSazimanjaOcitanja = `SELECT DISTINCT a.entity_id
	FROM record_versions a
	WHERE +a.entity = '` + EntityReadings + `'
		AND ` + uvjetOdlukeOcitanjaSQL("a.") + `
		AND ` + ledger.UvjetVremena("a.created_at") + `
		AND (EXISTS (SELECT 1 FROM record_versions b
				WHERE b.entity = '` + EntityReadings + `' AND b.entity_id = a.entity_id
					AND b.version_id > a.version_id AND ` + ledger.UvjetVremena("b.created_at") + `
					AND b.archived = 0 AND (b.supersedes = '' OR instr(b.payload, '"program":') > 0))
			OR (instr(a.payload, '"program":') > 0 AND NOT (` + programBezOdlukeSQL("a.payload") + `)
				AND EXISTS (SELECT 1 FROM record_versions b
					WHERE b.entity = '` + EntityReadings + `' AND b.entity_id = a.entity_id
						AND b.version_id <> a.version_id AND ` + ledger.UvjetVremena("b.created_at") + `)))`

// ocitanjaZaCuvanje vraća oznake očitanja čiju povijest sažimanje ne smije
// skratiti jer važeća verzija nije zadnja u knjizi ili se zadnja verzija
// programa poziva na stariju odluku osobe.
func ocitanjaZaCuvanje(ctx context.Context, q citacRedaka) ([]string, error) {
	var kandidati []string
	err := citajRedove(ctx, q, upitKandidataSazimanjaOcitanja, nil, func(rows *sql.Rows) error {
		var id string
		err := rows.Scan(&id)
		kandidati = append(kandidati, id)
		return err
	})
	if err != nil {
		return nil, err
	}
	var out []string
	for _, id := range kandidati {
		cuvaj, err := cuvaSeOcitanje(ctx, q, id)
		if err != nil {
			return nil, err
		}
		if cuvaj {
			out = append(out, id)
		}
	}
	return out, nil
}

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

// brzaOdlukaOcitanja prepoznaje najčešće oblike verzije očitanja bez čitanja
// cijelog JSON zapisa; false znači da treba puni odlukaOsobe.
func brzaOdlukaOcitanja(v ledger.Version) (string, bool) {
	imaProgram := bytes.Contains(v.Payload, []byte(`"program":`))
	switch {
	case v.Supersedes != "" && !imaProgram:
		return v.VersionID, true
	case imaProgram && jeBrziProgramBezOdluke(v.Payload):
		return "", true
	case !imaProgram && bytes.Contains(v.Payload, []byte(`"source":"`+models.ReadingSourceImport+`"`)):
		return "", true
	}
	return "", false
}

// dodajBezOdluke pamti najnoviju verziju očitanja koja ne nosi odluku osobe.
func (p *pracenjeOcitanja) dodajBezOdluke(id, versionID string) {
	if versionID > p.bezOdluke[id] {
		p.bezOdluke[id] = versionID
	}
}

// jeBrziProgramBezOdluke brzo prepoznaje u bajtovima JSON-a automatski upis
// programa bez prethodne odluke (iza="") čiji je kad jednak updated_at.
func jeBrziProgramBezOdluke(payload []byte) bool {
	if !bytes.Contains(payload, []byte(`"iza":""`)) {
		return false
	}
	i := bytes.Index(payload, []byte(`"kad":"`))
	if i < 0 {
		return false
	}
	ostatak := payload[i+len(`"kad":"`):]
	kraj := bytes.IndexByte(ostatak, '"')
	if kraj <= 0 || kraj > 40 {
		return false
	}
	var trazeno [64]byte
	n := copy(trazeno[:], `"updated_at":"`)
	n += copy(trazeno[n:], ostatak[:kraj+1])
	return bytes.Contains(payload, trazeno[:n])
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
