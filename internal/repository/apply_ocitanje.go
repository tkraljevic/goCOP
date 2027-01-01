package repository

import (
	"context"
	"database/sql"
	"encoding/json"
	"reflect"
	"time"

	"gocop/internal/ledger"
	"gocop/internal/models"
)

// Obrisano ili ispražnjeno preuzeto očitanje ne smije vratiti automatski
// ispravak telemetrije s drugog računala koje za brisanje ili pražnjenje još
// nije znalo. Površina očitanja zato se bira iz njegove povijesti u knjizi:
// automatski ispravak na grani koja ne poznaje brisanje ili pražnjenje
// preskače se, dok ručni upis, izmjena osobe i vraćanje uvijek vrijede.

func init() {
	ledger.PostaviPrethodnu(EntityReadings, func(povijest []ledger.Version) ledger.Version {
		return ocitanjeNaPovrsini(sIstomOznakom(povijest), nil)
	})
}

// zapisOcitanja drži verziju iz knjige i njezin pročitani sadržaj očitanja.
type zapisOcitanja struct {
	v  ledger.Version
	rd models.Reading
	ok bool
}

// provjeraRucnog javlja je li verziju očitanja upisao čovjek s tragom izmjene
// vodostaja, a ne automatski ispravak telemetrije.
type provjeraRucnog func(ledger.Version, models.Reading) bool

// verzijaOcitanjaZaPovrsinu bira verziju očitanja za površinu iz njegove
// povijesti u knjizi i javlja treba li je primijeniti.
func verzijaOcitanjaZaPovrsinu(ctx context.Context, rec *ledger.Recorder, v ledger.Version) (ledger.Version, bool, error) {
	sve, err := rec.History(ctx, EntityReadings, v.EntityID)
	if err == nil && len(sve) == 0 {
		err = ledger.ErrNoVersion
	}
	if err != nil {
		return v, false, err
	}
	povijest := sIstomOznakom(sve)
	if len(povijest) == 0 {
		return v, false, nil
	}
	izabrana := ocitanjeNaPovrsini(povijest, imaTragCovjekaRec(ctx, rec))
	return izabrana, izabrana.VersionID == v.VersionID || izabrana.VersionID != sve[0].VersionID, nil
}

// ocitanjeVerzijaNaPovrsini javlja prikazuje li se verzija očitanja na
// površini prema istom pravilu kao ocitanjeZaPovrsinu.
func ocitanjeVerzijaNaPovrsini(ctx context.Context, tx *sql.Tx, v ledger.Version) (bool, error) {
	povijest, err := povijestTx(ctx, tx, v.Entity, v.EntityID)
	if err != nil || len(povijest) == 0 {
		return false, err
	}
	izabrana := ocitanjeNaPovrsini(povijest, imaTragCovjekaQ(ctx, tx))
	return !izabrana.Archived && izabrana.VersionID == v.VersionID, nil
}

// ocitanjeNaPovrsini bira važeću verziju očitanja iz povijesti od najnovije
// prema najstarijoj, preskačući automatske ispravke koji nisu znali za
// brisanje ili pražnjenje očitanja.
func ocitanjeNaPovrsini(povijest []ledger.Version, rucniUpis provjeraRucnog) ledger.Version {
	if len(povijest) == 0 {
		return ledger.Version{}
	}
	if len(povijest) == 1 {
		return povijest[0]
	}
	zapisi, poOznaci := procitajPovijestOcitanja(povijest)
	uklonjeni := uklonjeneVerzije(zapisi, poOznaci)
	if len(uklonjeni) == 0 {
		return povijest[0]
	}
	for i := 0; i < len(zapisi)-1; i++ {
		if !preskociAutomatski(zapisi, poOznaci, i, uklonjeni, rucniUpis) {
			return zapisi[i].v
		}
	}
	return zapisi[len(zapisi)-1].v
}

// procitajPovijestOcitanja čita sadržaj svake verzije očitanja i slaže kazalo
// po oznaci verzije.
func procitajPovijestOcitanja(povijest []ledger.Version) ([]zapisOcitanja, map[string]int) {
	zapisi := make([]zapisOcitanja, len(povijest))
	poOznaci := make(map[string]int, len(povijest))
	for i, v := range povijest {
		var rd models.Reading
		ok := json.Unmarshal(v.Payload, &rd) == nil
		zapisi[i] = zapisOcitanja{v: v, rd: rd, ok: ok}
		poOznaci[v.VersionID] = i
	}
	return zapisi, poOznaci
}

// uklonjeneVerzije vraća položaje verzija koje su obrisale ili ispraznile
// preuzeto očitanje.
func uklonjeneVerzije(zapisi []zapisOcitanja, poOznaci map[string]int) []int {
	var out []int
	for i, z := range zapisi {
		if jeUklonjenoOcitanje(z, prethodnaVerzijaOcitanja(zapisi, poOznaci, z.v.Supersedes)) {
			out = append(out, i)
		}
	}
	return out
}

// prethodnaVerzijaOcitanja vraća verziju koju tražena oznaka zamjenjuje ili
// prazan zapis kad je u povijesti nema.
func prethodnaVerzijaOcitanja(zapisi []zapisOcitanja, poOznaci map[string]int, oznaka string) zapisOcitanja {
	if i, ima := poOznaci[oznaka]; ima {
		return zapisi[i]
	}
	return zapisOcitanja{}
}

// jeUklonjenoOcitanje javlja da je verzija obrisala preuzeto očitanje ili mu
// ispraznila vodostaj.
func jeUklonjenoOcitanje(z, stari zapisOcitanja) bool {
	if !z.ok || !z.rd.JePreuzeto() {
		return false
	}
	return z.v.Archived || z.rd.LevelCm == nil || ispraznjenNizvodni(z, stari)
}

// ispraznjenNizvodni javlja da je verzija ispraznila nizvodni vodostaj koji je
// postojao na prethodnoj verziji.
func ispraznjenNizvodni(z, stari zapisOcitanja) bool {
	return z.rd.Level2Cm == nil && stari.ok && stari.rd.Level2Cm != nil
}

// preskociAutomatski javlja da verziju na položaju i treba preskočiti jer je
// automatski ispravak na grani koja nije znala za starije brisanje ili
// pražnjenje.
func preskociAutomatski(zapisi []zapisOcitanja, poOznaci map[string]int, i int, uklonjeni []int, rucniUpis provjeraRucnog) bool {
	u, ima := nepoznatoUklanjanje(zapisi, poOznaci, i, uklonjeni)
	if !ima {
		return false
	}
	stari := prethodnaVerzijaOcitanja(zapisi, poOznaci, zapisi[i].v.Supersedes)
	return jeAutomatskiIspravak(zapisi[i], stari, zapisi[u], rucniUpis)
}

// nepoznatoUklanjanje traži starije brisanje ili pražnjenje koje nije predak
// verzije na položaju i.
func nepoznatoUklanjanje(zapisi []zapisOcitanja, poOznaci map[string]int, i int, uklonjeni []int) (int, bool) {
	for _, u := range uklonjeni {
		if u > i && !jePredakOcitanja(zapisi, poOznaci, i, zapisi[u].v.VersionID) {
			return u, true
		}
	}
	return 0, false
}

// jePredakOcitanja javlja nalazi li se verzija trazeni u lancu zamijenjenih
// verzija ispred položaja i.
func jePredakOcitanja(zapisi []zapisOcitanja, poOznaci map[string]int, i int, trazeni string) bool {
	trenutni := zapisi[i].v.Supersedes
	for korak := 0; trenutni != "" && korak < len(zapisi); korak++ {
		if trenutni == trazeni {
			return true
		}
		sljedeci, ima := poOznaci[trenutni]
		if !ima {
			return false
		}
		trenutni = zapisi[sljedeci].v.Supersedes
	}
	return false
}

// jeAutomatskiIspravak javlja je li verzija z automatski ispravak telemetrije
// (ili istodobno preuzimanje već obrisanog sata), a ne izmjena osobe.
func jeAutomatskiIspravak(z, stari, uklonjeno zapisOcitanja, rucniUpis provjeraRucnog) bool {
	if !jeZivoPreuzeto(z) {
		return false
	}
	if stari.ok {
		return !stari.v.Archived && ispravljenVodostaj(z, stari, rucniUpis)
	}
	return automatskiBezPrethodne(z, uklonjeno, rucniUpis)
}

// jeZivoPreuzeto javlja da je verzija živo preuzeto očitanje s vodostajem.
func jeZivoPreuzeto(z zapisOcitanja) bool {
	return !z.v.Archived && z.ok && z.rd.JePreuzeto() && z.rd.LevelCm != nil
}

// automatskiBezPrethodne procjenjuje automatski ispravak kad prethodne
// verzije nema u povijesti (sažimanje ili istodobno preuzimanje bez nje).
func automatskiBezPrethodne(z, uklonjeno zapisOcitanja, rucniUpis provjeraRucnog) bool {
	if z.v.Supersedes == "" {
		return uklonjeno.v.Archived && istoOsimIspravka(z.rd, uklonjeno.rd)
	}
	if uklonjeno.v.Archived && uklonjeno.rd.LevelCm != nil {
		return ispravljenVodostaj(z, uklonjeno, rucniUpis)
	}
	return z.rd.SirovoCm != nil && istoOsimIspravka(z.rd, uklonjeno.rd)
}

// ispravljenVodostaj javlja da je verzija z promijenila samo vodostaj (i
// izvedeni protok) kao automatski ispravak telemetrije u odnosu na stari.
func ispravljenVodostaj(z, stari zapisOcitanja, rucniUpis provjeraRucnog) bool {
	if !ispravakVodostaja(z.rd, stari.rd) || !istoOsimIspravka(z.rd, stari.rd) {
		return false
	}
	return z.rd.SirovoCm != nil || rucniUpis == nil || !rucniUpis(z.v, z.rd)
}

// ispravakVodostaja javlja da promjena vodostaja i vrijednosti uređaja
// odgovara automatskom ispravku (postavljanje ili skidanje pomaka).
func ispravakVodostaja(novo, staro models.Reading) bool {
	if staro.LevelCm == nil || *novo.LevelCm == *staro.LevelCm {
		return false
	}
	if novo.SirovoCm != nil {
		return *novo.SirovoCm == sirovoOcitanja(staro)
	}
	return staro.SirovoCm != nil && *novo.LevelCm == *staro.SirovoCm
}

// sirovoOcitanja vraća vrijednost mjernog uređaja očitanja s vodostajem.
func sirovoOcitanja(rd models.Reading) int {
	if rd.SirovoCm != nil {
		return *rd.SirovoCm
	}
	return *rd.LevelCm
}

// istoOsimIspravka javlja da su sva polja očitanja osim vodostaja, vrijednosti
// uređaja, protoka i metapodataka upisa jednaka.
func istoOsimIspravka(a, b models.Reading) bool {
	return reflect.DeepEqual(bezPoljaIspravka(a), bezPoljaIspravka(b))
}

// bezPoljaIspravka briše polja koja smije promijeniti automatski ispravak ili
// spomenik brisanja, radi usporedbe ostalih polja očitanja.
func bezPoljaIspravka(r models.Reading) models.Reading {
	r.LevelCm, r.SirovoCm = nil, nil
	r.FlowM3s, r.FlowMethod, r.FlowNote = nil, "", ""
	r.ObrisaoID, r.Izdanje = "", ""
	r.CreatedAt, r.UpdatedAt = time.Time{}, time.Time{}
	r.MeasuredAt = r.MeasuredAt.UTC()
	return r
}

// imaTragCovjekaRec provjerava kroz knjigu verzija ima li čvor verzije v trag
// ručnog upisa baš te vrijednosti vodostaja.
func imaTragCovjekaRec(ctx context.Context, rec *ledger.Recorder) provjeraRucnog {
	return func(v ledger.Version, rd models.Reading) bool {
		if rec == nil || rd.LevelCm == nil {
			return false
		}
		tragID := idTragaVodostaja(rd)
		verzije, err := rec.History(ctx, EntityOdbacena, tragID)
		if err != nil {
			return false
		}
		return verzijaTragaNosiBroj(verzije, v.NodeID, v.VersionID, rd.ID.String(), *rd.LevelCm)
	}
}

// imaTragCovjekaQ provjerava u transakciji ili bazi ima li čvor verzije v trag
// ručnog upisa baš te vrijednosti vodostaja.
func imaTragCovjekaQ(ctx context.Context, q citacRedaka) provjeraRucnog {
	return func(v ledger.Version, rd models.Reading) bool {
		if q == nil || rd.LevelCm == nil {
			return false
		}
		return tragUpisaoBroj(ctx, q, idTragaVodostaja(rd), v.NodeID, v.VersionID, rd.ID.String(), *rd.LevelCm)
	}
}

// idTragaVodostaja je identitet traga izmjene vodostaja za zadano očitanje.
func idTragaVodostaja(rd models.Reading) string {
	return idOdbacene(models.OdbacenaVrijednost{
		Letva: rd.GaugeKey(),
		Kad:   rd.MeasuredAt,
		Polje: models.PoljeIspravakVodostaja,
		Izvor: rd.Origin,
	})
}

// verzijaTragaNosiBroj javlja je li zadnja verzija traga istog čvora neposredno
// prije verzije očitanja zapisala ručni upis vodostaja cm.
func verzijaTragaNosiBroj(verzije []ledger.Version, cvor, prijeVerzije, ocitanjeID string, cm int) bool {
	for _, t := range verzije {
		if t.NodeID == cvor && !t.Archived && t.VersionID < prijeVerzije {
			return sadrzajTragaNosiBroj(t.Payload, ocitanjeID, cm)
		}
	}
	return false
}

// tragUpisaoBroj čita zadnju verziju traga istog čvora prije verzije očitanja i
// provjerava nosi li ručni upis vodostaja cm.
func tragUpisaoBroj(ctx context.Context, q citacRedaka, tragID, cvor, prijeVerzije, ocitanjeID string, cm int) bool {
	var sadrzaj string
	nasao := false
	err := citajRedove(ctx, q, `SELECT payload FROM record_versions
		WHERE entity = ? AND entity_id = ? AND +node_id = ? AND archived = 0 AND version_id < ?
			AND `+ledger.UvjetVremena("created_at")+`
		ORDER BY version_id DESC LIMIT 1`,
		[]any{EntityOdbacena, tragID, cvor, prijeVerzije}, func(rows *sql.Rows) error {
			nasao = true
			return rows.Scan(&sadrzaj)
		})
	return err == nil && nasao && sadrzajTragaNosiBroj([]byte(sadrzaj), ocitanjeID, cm)
}

// sadrzajTragaNosiBroj provjerava je li sadržaj traga nevraćen ručni upis
// vodostaja cm za zadano očitanje.
func sadrzajTragaNosiBroj(sadrzaj []byte, ocitanjeID string, cm int) bool {
	var o models.OdbacenaVrijednost
	if json.Unmarshal(sadrzaj, &o) != nil || o.Vraceno || o.Ocitanje != ocitanjeID {
		return false
	}
	return o.Upisano != nil && o.Upisano.Cm != nil && *o.Upisano.Cm == cm
}

// upitKandidataSazimanjaOcitanja nalazi iz knjige verzija očitanja čija
// povijest može imati brisanje ili pražnjenje iza kojeg stoji noviji
// automatski ispravak; ne oslanja se na površinske tablice.
var upitKandidataSazimanjaOcitanja = `SELECT v.entity_id
	FROM (SELECT entity_id FROM record_versions WHERE entity = '` + EntityReadings + `'
		GROUP BY entity_id HAVING COUNT(*) > 1) z
	JOIN record_versions v ON v.entity = '` + EntityReadings + `' AND v.entity_id = z.entity_id
	WHERE ` + ledger.UvjetVremena("v.created_at") + `
	GROUP BY v.entity_id
	HAVING MAX(CASE WHEN v.archived = 1 THEN v.version_id END)
			< MAX(CASE WHEN v.archived = 0 THEN v.version_id END)
		OR MAX(CASE WHEN v.archived = 0 AND json_valid(v.payload)
				AND json_extract(v.payload, '$.source') = '` + models.ReadingSourceImport + `'
				AND json_extract(v.payload, '$.level_cm') IS NULL THEN v.version_id END)
			< MAX(CASE WHEN v.archived = 0 AND json_valid(v.payload)
				AND json_extract(v.payload, '$.level_cm') IS NOT NULL THEN v.version_id END)
		OR (MAX(CASE WHEN json_valid(v.payload) AND json_extract(v.payload, '$.level2_cm') IS NOT NULL THEN 1 ELSE 0 END) = 1
			AND MAX(CASE WHEN v.archived = 0 AND json_valid(v.payload)
					AND json_extract(v.payload, '$.source') = '` + models.ReadingSourceImport + `'
					AND json_extract(v.payload, '$.level2_cm') IS NULL THEN v.version_id END)
				< MAX(CASE WHEN v.archived = 0 THEN v.version_id END))`

// ocitanjaZaCuvanje vraća oznake očitanja čiju povijest sažimanje ne smije
// skratiti jer na površini ne stoji njihova zadnja verzija u knjizi.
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

// dodajOcitanjaZaCuvanje dodaje u oznake očitanja koja sažimanje mora čuvati.
func dodajOcitanjaZaCuvanje(ctx context.Context, q citacRedaka, oznake map[string]bool) error {
	ocitanja, err := ocitanjaZaCuvanje(ctx, q)
	for _, id := range ocitanja {
		oznake[id] = true
	}
	return err
}

// cuvaSeOcitanje javlja razlikuje li se važeća verzija očitanja za površinu od
// njegove najnovije verzije u knjizi.
func cuvaSeOcitanje(ctx context.Context, q citacRedaka, id string) (bool, error) {
	povijest, err := povijestOcitanjaQ(ctx, q, id)
	if err != nil || len(povijest) < 2 {
		return false, err
	}
	izabrana := ocitanjeNaPovrsini(povijest, imaTragCovjekaQ(ctx, q))
	return izabrana.VersionID != povijest[0].VersionID, nil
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
