package repository

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"strconv"
	"time"

	"gocop/internal/ledger"
	"gocop/internal/models"
	"gocop/internal/sadrzaj"
)

// Spremište sadržaja je jedno za cijeli program: repozitoriji ga koriste
// pri objavi i ovjeri, a primjena razmjene pri ugradnji tuđih verzija.
// Postavlja se jednom pri pokretanju; bez njega se izvornici ne mogu ni
// spremiti ni pročitati, i to je greška, ne tiha degradacija.
var spremiste *sadrzaj.Spremiste

// SetSpremiste postavlja spremište sadržaja za sve repozitorije
func SetSpremiste(s *sadrzaj.Spremiste) { spremiste = s }

// Spremiste vraća postavljeno spremište; nil kad nije otvoreno
func Spremiste() *sadrzaj.Spremiste { return spremiste }

var errBezSpremista = errors.New("spremište sadržaja nije otvoreno")

// spremiSadrzaj upisuje bajtove u spremište i vraća njihov otisak. Veza kaže
// koji zapis sadržaj drži živim, pa sadržaj ne ostane siroče ni na tren.
func spremiSadrzaj(ctx context.Context, vrsta string, b []byte, v sadrzaj.Veza) (string, error) {
	if spremiste == nil {
		return "", errBezSpremista
	}
	return spremiste.Upisi(ctx, vrsta, b, "ovdje", v)
}

// ucitajSadrzaj vraća bajtove po otisku; prazno kad ih ovaj čvor nema
func ucitajSadrzaj(ctx context.Context, otisak string) []byte {
	if spremiste == nil || otisak == "" {
		return nil
	}
	b, _, err := spremiste.Citaj(ctx, otisak)
	if err != nil {
		return nil
	}
	return b
}

// primiSadrzajZapisa ugrađuje sadržaj koji opisuje primljena verzija.
// Stariji čvorovi šalju bajtove u samom zapisu, pa se spreme i dalje vode po
// otisku; noviji šalju samo otisak, a bajtovi se traže posebno.
func primiSadrzajZapisa(ctx context.Context, otisak, vrsta string, bajtova int, b []byte, v sadrzaj.Veza) error {
	if spremiste == nil {
		return nil
	}
	if len(b) > 0 {
		return spremiste.UpisiProvjereno(ctx, otisak, vrsta, b, "razmjena", v)
	}
	if otisak == "" {
		return nil
	}
	if err := spremiste.Vezi(ctx, otisak, v); err != nil {
		return err
	}
	return spremiste.Zeli(ctx, otisak, vrsta, bajtova, "pretplata", v.Kanal)
}

// ---- izvornici: PDF uz zapis, po otisku ----

// spremiPDF upisuje PDF u spremište i vraća opis izvornika bez bajtova,
// kakav ide u glavnu bazu i u knjigu verzija
func spremiPDF(ctx context.Context, entitet, id, kanal string, pdf []byte, sazetak string, now time.Time) (models.IzvornikLista, error) {
	otisak, err := spremiSadrzaj(ctx, "application/pdf", pdf,
		sadrzaj.Veza{Entitet: entitet, EntitetID: id, Uloga: "izvornik", Kanal: kanal})
	if err != nil {
		return models.IzvornikLista{}, err
	}
	return models.IzvornikLista{ListID: id, Otisak: otisak, Bajtova: len(pdf), Vrsta: "application/pdf",
		Sazetak: sazetak, UpdatedAt: now}, nil
}

// ucitajPDF puni bajtove izvornika iz spremišta; kad ih čvor nema, zapis
// ostaje bez bajtova, s otiskom po kojem se mogu dohvatiti
func ucitajPDF(ctx context.Context, iz *models.IzvornikLista) {
	iz.PDF = ucitajSadrzaj(ctx, iz.Otisak)
}

// primiIzvornik ugrađuje izvornik primljen razmjenom
func primiIzvornik(ctx context.Context, entitet, kanal string, iz *models.IzvornikLista) error {
	popuniOpis(&iz.Otisak, &iz.Bajtova, &iz.Vrsta, iz.PDF)
	err := primiSadrzajZapisa(ctx, iz.Otisak, iz.Vrsta, iz.Bajtova, iz.PDF,
		sadrzaj.Veza{Entitet: entitet, EntitetID: iz.ListID, Uloga: "izvornik", Kanal: kanal})
	iz.PDF = nil // u glavnu bazu ide samo otisak
	return err
}

// popuniOpis dopunjuje otisak, veličinu i vrstu kad ih zapis nema, a nosi
// bajtove: tako izgleda zapis sa starijeg čvora
func popuniOpis(otisak *string, bajtova *int, vrsta *string, b []byte) {
	if len(b) > 0 {
		if *otisak == "" {
			*otisak = sadrzaj.Otisak(b)
		}
		if *bajtova == 0 {
			*bajtova = len(b)
		}
	}
	if *vrsta == "" {
		*vrsta = "application/pdf"
	}
}

// ZadrziSadrzajNacrtaPrijave vraća provjeru za otpuštanje starog primljenog
// sadržaja: čuva sadržaj vezan uz prijavu s terena koja još nije objavljena
// (nacrt), dok se fotografije objavljenih i obrisanih prijava smiju otpustiti
func ZadrziSadrzajNacrtaPrijave(db *sql.DB) sadrzaj.TrebaZapisu {
	return func(ctx context.Context, _, entitet, id string) (bool, error) {
		if entitet != EntityPrijave || id == "" {
			return false, nil
		}
		var objavljeno sql.NullTime
		err := db.QueryRowContext(ctx, `SELECT objavljeno_at FROM prijave WHERE id = ?`, id).Scan(&objavljeno)
		if errors.Is(err, sql.ErrNoRows) {
			return false, nil
		}
		if err != nil {
			return false, err
		}
		return !objavljeno.Valid, nil
	}
}

// ---- fotografije prijava ----

// primiSlikePrijave veže fotografije primljene prijave uz njihov sadržaj i
// upisuje što nedostaje na popis za dohvat. Fotografije objavljenih prijava
// ne traže se kad je uključeno brisanje odmah po objavi (a želja ostala s
// nacrta ili otprije uklanja se) ni kad im je prošao rok čuvanja: ovaj čvor
// ih je namjerno otpustio, pa bi ih razmjena inače vraćala u krug.
func primiSlikePrijave(ctx context.Context, tx *sql.Tx, p *models.PrijavaSTerena, kanal string) {
	if spremiste == nil || len(p.Slike) == 0 {
		return
	}
	slikeOdmah, trazi := traziSlikePrijave(ctx, tx, p)
	for _, sl := range p.Slike {
		if sl.Sadrzaj == "" {
			continue // opis otprije spremišta: fotografija se ne da dohvatiti
		}
		veza := sadrzaj.Veza{Entitet: EntityPrijave, EntitetID: p.ID, Uloga: ulogaSlike(sl.ID), Kanal: kanal}
		primiJednuSlikuPrijave(ctx, sl, veza, kanal, slikeOdmah, trazi)
	}
}

// primiJednuSlikuPrijave veže jednu fotografiju prijave i po potrebi je
// stavlja na popis za dohvat. Kad se slike brišu odmah po objavi, a ovdje
// fotografije nema, miče joj vezu i želju. Fotografija koja je već ovdje
// ostaje do isteka roka: prijava je možda objavljena prije nego što je
// brisanje uključeno.
func primiJednuSlikuPrijave(ctx context.Context, sl models.SlikaPrijave, veza sadrzaj.Veza, kanal string, slikeOdmah, trazi bool) {
	if slikeOdmah && !spremiste.Ima(ctx, sl.Sadrzaj) {
		if _, err := spremiste.OdveziIUkloni(ctx, sl.Sadrzaj, "image/jpeg", veza); err != nil {
			log.Printf("slike prijave %s: uklanjanje %s: %v", veza.EntitetID, sl.ID, err)
		}
		return
	}
	if err := spremiste.Vezi(ctx, sl.Sadrzaj, veza); err != nil {
		return
	}
	if trazi {
		if err := spremiste.Zeli(ctx, sl.Sadrzaj, "image/jpeg", sl.Bajtova, "pretplata", kanal); err != nil {
			log.Printf("slike prijave %s: zahtjev za %s: %v", veza.EntitetID, sl.ID, err)
		}
	}
}

// traziSlikePrijave javlja brišu li se slike objavljene prijave odmah i treba
// li ih staviti na popis za dohvat. Nacrt uvijek čuva svoje slike.
func traziSlikePrijave(ctx context.Context, tx *sql.Tx, p *models.PrijavaSTerena) (slikeOdmah, trazi bool) {
	if p.ObjavljenoAt == nil {
		return false, true
	}
	o := opcijeSlika(ctx, tx)
	if o.SlikeOdmah {
		return true, false
	}
	return false, p.ObjavljenoAt.After(time.Now().AddDate(0, 0, -o.CuvanjeSlika()))
}

// opcijeSlika čita opće opcije za čuvanje fotografija. Kad se opcije ne daju
// pročitati, vrijede zadane (180 dana, bez brisanja odmah), da se ne traže
// fotografije koje su sva računala odavno obrisala: takve bi zauvijek ostale
// na popisu za dohvat. Ako je pravi rok dulji, fotografije koje su zato
// izostale zatraži iduće pokretanje programa (ReplaySurface), čim su opcije
// opet čitljive. Dnevno brisanje po zadanom roku ne smije raditi, pa rok
// čita samo.
func opcijeSlika(ctx context.Context, tx *sql.Tx) models.Opcije {
	var vrijednost string
	if err := tx.QueryRowContext(ctx, `SELECT vrijednost FROM postavke WHERE id = ?`, PostavkaOpcije).Scan(&vrijednost); err != nil {
		return models.Opcije{}
	}
	var o models.Opcije
	if json.Unmarshal([]byte(vrijednost), &o) != nil {
		return models.Opcije{}
	}
	return o
}

// ---- jednokratno seljenje izvornika u spremište ----

// preseljenje opisuje jednu tablicu izvornika otprije spremišta sadržaja
type preseljenje struct {
	stara   string // tablica s bajtovima, sklonjena pod starim imenom
	nova    string // tablica koja nosi otisak
	kljuc   string // stupac s identifikatorom zapisa
	vrijeme string // stupac s vremenom
	entitet string // entitet u knjizi verzija
	vlasnik string // entitet zapisa koji izvornik drži živim
	kanal   func(ctx context.Context, db *sql.DB, id string) string
}

var preseljenja = []preseljenje{
	{stara: "prijave_izvornici_stari", nova: "prijave_izvornici", kljuc: "prijava_id", vrijeme: "updated_at",
		entitet: EntityPrijaveIzvornici, vlasnik: EntityPrijave, kanal: kanalPrijaveIz},
	{stara: "vodocuvarski_izvornici_stari", nova: "vodocuvarski_izvornici", kljuc: "list_id", vrijeme: "updated_at",
		entitet: EntityVodocuvarskiIzvornici, vlasnik: EntityVodocuvarski},
	{stara: "journal_izvornici_stari", nova: "journal_izvornici", kljuc: "journal_id", vrijeme: "updated_at",
		entitet: EntityJournalIzvornici, vlasnik: EntityJournals, kanal: kanalDnevnikaIz},
	{stara: "akti_izvornici_stari", nova: "akti_izvornici", kljuc: "akt_id", vrijeme: "created_at",
		entitet: EntityIzvornici, vlasnik: EntityAkti},
}

// kanalPrijaveIz čita kanal prijave iz tablice, za seljenje izvornika
func kanalPrijaveIz(ctx context.Context, db *sql.DB, id string) string {
	var area int
	var datum string
	if err := db.QueryRowContext(ctx, `SELECT area_id, datum FROM prijave WHERE id = ?`, id).Scan(&area, &datum); err != nil || len(datum) < 4 {
		return ""
	}
	g, _ := strconv.Atoi(datum[:4])
	return ledger.ChannelFor(ledger.ChannelPrijave, area, g)
}

// kanalDnevnikaIz čita kanal dnevnika, za seljenje njegova izvornika
func kanalDnevnikaIz(ctx context.Context, db *sql.DB, id string) string {
	var kanal sql.NullString
	_ = db.QueryRowContext(ctx, `SELECT channel FROM journals WHERE id = ?`, id).Scan(&kanal)
	return kanal.String
}

// PreseliSadrzaj seli PDF-ove i fotografije iz tablica otprije spremišta
// sadržaja u spremište i prepisuje njihove verzije u knjizi tako da nose
// samo otisak. Uz popravak vremena nastanka (ledger.Recorder.PopraviNastanak)
// jedina iznimka od pravila da se knjiga ne prepisuje: radi se jednom, na
// svakom čvoru, i verzija zadržava isti version_id. Vraća koliko je datoteka
// preseljeno i koliko bajtova.
func PreseliSadrzaj(ctx context.Context, db *sql.DB) (int, int64, error) {
	var ukupno int
	var bajtova int64
	for _, p := range preseljenja {
		n, b, err := preseliJednu(ctx, db, p)
		ukupno += n
		bajtova += b
		if err != nil {
			return ukupno, bajtova, fmt.Errorf("%s: %w", p.nova, err)
		}
	}
	n, b, err := preseliSlike(ctx, db)
	ukupno += n
	bajtova += b
	if err != nil {
		return ukupno, bajtova, fmt.Errorf("fotografije prijava: %w", err)
	}
	return ukupno, bajtova, nil
}

type staraSlika struct {
	id, prijavaID string
	jpg           []byte
}

// citajStareSlike čita sve fotografije iz stare tablice prijave_slike_stari.
func citajStareSlike(ctx context.Context, db *sql.DB) ([]staraSlika, error) {
	rows, err := db.QueryContext(ctx, `SELECT id, prijava_id, slika FROM prijave_slike_stari`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var redovi []staraSlika
	for rows.Next() {
		var r staraSlika
		if err := rows.Scan(&r.id, &r.prijavaID, &r.jpg); err != nil {
			return nil, err
		}
		redovi = append(redovi, r)
	}
	return redovi, rows.Err()
}

// preseliSlike premješta fotografije prijava iz stare tablice u spremište.
// Opis fotografije u knjizi verzija ostaje kakav je bio: otisak smanjene
// slike u njemu nose tek fotografije snimljene nakon ove promjene, a stare
// se nalaze po vezi s oznakom fotografije, pa i dalje rade na ovom čvoru.
func preseliSlike(ctx context.Context, db *sql.DB) (int, int64, error) {
	var ima int
	if err := db.QueryRowContext(ctx, `SELECT count(*) FROM sqlite_master WHERE type = 'table' AND name = 'prijave_slike_stari'`).Scan(&ima); err != nil {
		return 0, 0, err
	}
	if ima == 0 {
		return 0, 0, nil
	}
	if spremiste == nil {
		return 0, 0, errBezSpremista
	}
	redovi, err := citajStareSlike(ctx, db)
	if err != nil {
		return 0, 0, err
	}
	var n int
	var bajtova int64
	for _, r := range redovi {
		if len(r.jpg) == 0 {
			continue
		}
		if _, err := spremiSadrzaj(ctx, "image/jpeg", r.jpg, sadrzaj.Veza{
			Entitet: EntityPrijave, EntitetID: r.prijavaID, Uloga: ulogaSlike(r.id),
			Kanal: kanalPrijaveIz(ctx, db, r.prijavaID)}); err != nil {
			return n, bajtova, err
		}
		if _, err := db.ExecContext(ctx, `DELETE FROM prijave_slike_stari WHERE id = ?`, r.id); err != nil {
			return n, bajtova, err
		}
		n++
		bajtova += int64(len(r.jpg))
	}
	var ostalo int
	if err := db.QueryRowContext(ctx, `SELECT count(*) FROM prijave_slike_stari`).Scan(&ostalo); err != nil {
		return n, bajtova, err
	}
	if ostalo == 0 {
		if _, err := db.ExecContext(ctx, `DROP TABLE prijave_slike_stari`); err != nil {
			return n, bajtova, err
		}
	}
	return n, bajtova, nil
}

func preseliJednu(ctx context.Context, db *sql.DB, p preseljenje) (int, int64, error) {
	var ima int
	if err := db.QueryRowContext(ctx, `SELECT count(*) FROM sqlite_master WHERE type = 'table' AND name = ?`, p.stara).Scan(&ima); err != nil {
		return 0, 0, err
	}
	if ima == 0 {
		return 0, 0, nil
	}
	if spremiste == nil {
		return 0, 0, errBezSpremista
	}
	type red struct {
		id, sazetak string
		pdf         []byte
		kad         time.Time
	}
	rows, err := db.QueryContext(ctx, fmt.Sprintf(`SELECT %s, pdf, sazetak, %s FROM %s`, p.kljuc, p.vrijeme, p.stara))
	if err != nil {
		return 0, 0, err
	}
	var redovi []red
	for rows.Next() {
		var r red
		if err := rows.Scan(&r.id, &r.pdf, &r.sazetak, &r.kad); err != nil {
			rows.Close()
			return 0, 0, err
		}
		redovi = append(redovi, r)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return 0, 0, err
	}

	upsert := fmt.Sprintf(`INSERT INTO %s (%s, otisak, bajtova, vrsta, sazetak, %s) VALUES (?, ?, ?, ?, ?, ?)
		ON CONFLICT(%s) DO UPDATE SET otisak = excluded.otisak, bajtova = excluded.bajtova, vrsta = excluded.vrsta,
			sazetak = excluded.sazetak, %s = excluded.%s`, p.nova, p.kljuc, p.vrijeme, p.kljuc, p.vrijeme, p.vrijeme)

	var n int
	var bajtova int64
	for _, r := range redovi {
		if len(r.pdf) == 0 {
			continue
		}
		kanal := ""
		if p.kanal != nil {
			kanal = p.kanal(ctx, db, r.id)
		}
		otisak, err := spremiSadrzaj(ctx, "application/pdf", r.pdf,
			sadrzaj.Veza{Entitet: p.vlasnik, EntitetID: r.id, Uloga: "izvornik", Kanal: kanal})
		if err != nil {
			return n, bajtova, err
		}
		// tek kad spremište potvrdi da sadržaj ima, glavna baza smije zaboraviti bajtove
		if !spremiste.Ima(ctx, otisak) {
			return n, bajtova, fmt.Errorf("izvornik %s nije u spremištu nakon upisa", r.id)
		}
		tx, err := db.BeginTx(ctx, nil)
		if err != nil {
			return n, bajtova, err
		}
		if _, err := tx.ExecContext(ctx, upsert, r.id, otisak, len(r.pdf), "application/pdf", r.sazetak, r.kad); err != nil {
			tx.Rollback()
			return n, bajtova, err
		}
		if err := prepisiVerzije(ctx, tx, p.entitet, r.id, otisak, len(r.pdf)); err != nil {
			tx.Rollback()
			return n, bajtova, err
		}
		if _, err := tx.ExecContext(ctx, fmt.Sprintf(`DELETE FROM %s WHERE %s = ?`, p.stara, p.kljuc), r.id); err != nil {
			tx.Rollback()
			return n, bajtova, err
		}
		if err := tx.Commit(); err != nil {
			return n, bajtova, err
		}
		n++
		bajtova += int64(len(r.pdf))
	}
	var ostalo int
	if err := db.QueryRowContext(ctx, fmt.Sprintf(`SELECT count(*) FROM %s`, p.stara)).Scan(&ostalo); err != nil {
		return n, bajtova, err
	}
	if ostalo == 0 {
		if _, err := db.ExecContext(ctx, fmt.Sprintf(`DROP TABLE %s`, p.stara)); err != nil {
			return n, bajtova, err
		}
	}
	return n, bajtova, nil
}

// prepisiVerzije mijenja verzije izvornika u knjizi: bajtovi van, otisak u.
// Ostatak zapisa (sažetak, vrijeme) ostaje kakav je bio. Prepisuje svaku
// verziju koja nosi bajtove PDF-a, svoju i tuđu (Odluke (26. 11. 2026.),
// 11, dopuna). Takve su samo verzije od prije spremišta (#647), a potpis
// nastaje tek poslije, pa potpisane među njima ne bi smjelo biti. Ako ipak
// naiđe na potpisanu, skine joj potpis i ključ autora, jer prepisanoj ne
// bi vrijedio, i zapiše to u dnevnik.
func prepisiVerzije(ctx context.Context, tx *sql.Tx, entitet, id, otisak string, bajtova int) error {
	rows, err := tx.QueryContext(ctx, `SELECT version_id, payload, potpis FROM record_versions WHERE entity = ? AND entity_id = ?`, entitet, id)
	if err != nil {
		return err
	}
	type v struct{ id, payload, potpis string }
	var verzije []v
	for rows.Next() {
		var x v
		if err := rows.Scan(&x.id, &x.payload, &x.potpis); err != nil {
			rows.Close()
			return err
		}
		verzije = append(verzije, x)
	}
	err = rows.Err()
	rows.Close()
	if err != nil {
		return err
	}
	for _, x := range verzije {
		body, ok := bezBajtova(x.payload, otisak, bajtova)
		if !ok {
			continue
		}
		if x.potpis != "" {
			log.Printf("seljenje PDF-ova: verzija %s (%s/%s) nosila je potpis, a prepisana ide bez njega", x.id, entitet, id)
		}
		if _, err := tx.ExecContext(ctx, `UPDATE record_versions SET payload = ?, potpis = '', kljuc_autora = '' WHERE version_id = ?`, body, x.id); err != nil {
			return err
		}
	}
	return nil
}

// bezBajtova je zapis izvornika s otiskom umjesto bajtova PDF-a. Vraća
// false kad zapis nije JSON objekt ili bajtova u sebi nema.
func bezBajtova(payload, otisak string, bajtova int) (string, bool) {
	var zapis map[string]any
	if err := json.Unmarshal([]byte(payload), &zapis); err != nil {
		return "", false
	}
	if _, ima := zapis["pdf"]; !ima {
		return "", false
	}
	delete(zapis, "pdf")
	zapis["otisak"], zapis["bajtova"], zapis["vrsta"] = otisak, bajtova, "application/pdf"
	body, _ := json.Marshal(zapis) // mapa pročitana iz JSON-a uvijek se da zapisati
	return string(body), true
}
