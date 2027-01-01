package peers

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"strings"

	"gocop/internal/ledger"
)

// Brisanje kanala s ovog računala. Što pretplata više ne pokriva, korisnik
// smije obrisati da oslobodi mjesto, ali briše se samo ono što je stiglo s
// drugih čvorova. Ono što je nastalo ovdje ostaje, jer ga možda još nijedan
// drugi čvor nema (Odluke (13. 10. 2026.)): laptop bez veze napiše list s
// fotografijom, pa makne praćenje svog područja. Do 0.0.38 brisanje je
// odnosilo i takav list.
//
// Pregled prije brisanja i samo brisanje računa ista funkcija
// (brisanjeKanala), istim uvjetima, pa potvrda ne može obećati drukčije od
// onoga što se obriše.
//
// Zapis nastao ovdje koji je drugi čvor poslije mijenjao ili obrisao ostaje
// onakav kakav je nastao ovdje: tuđa izmjena odlazi s površine zajedno s
// tuđom verzijom, a tuđe brisanje ostaje kao vlastiti spomenik. Inače bi
// površina pokazivala ono čega u knjizi više nema, a pokretanje programa
// (ReplaySurface, ObnoviPovrsinu) vratilo bi zapis na zadnju vlastitu
// verziju, i obrisani zapis vratilo u život.

// Brisanje kaže što brisanje jednog kanala odnese s ovog računala i što
// ostavi. Zapis je redak tablice iz koraka kanala koje je prijavila
// aplikacija (PrijaviBrisanje). Dokument je sadržaj po otisku (npr. PDF ili
// fotografija) koji računalo drži. Verzije su povijest zapisa u knjizi.
type Brisanje struct {
	Kanal            string `json:"kanal"`
	Zapisa           int    `json:"zapisa"`
	Dokumenata       int    `json:"dokumenata"`
	Bajtova          int64  `json:"bajtova"`
	Verzija          int    `json:"verzija"`
	OstajeZapisa     int    `json:"ostaje_zapisa"`
	OstajeDokumenata int    `json:"ostaje_dokumenata"`
	OstajeVerzija    int    `json:"ostaje_verzija"`
}

// PregledBrisanja kaže što bi PurgeChannel obrisao, a ne briše ništa
func (s *Service) PregledBrisanja(ctx context.Context, kanal string) (Brisanje, error) {
	return s.brisanjeKanala(ctx, kanal, false)
}

// PurgeChannel briše s ovog računala kanal koji pretplata više ne pokriva:
// zapise i verzije koji su stigli s drugih čvorova i dokumente koji su
// stigli uz njih. Kanal pod pretplatom ne briše se, jer bi se vratio prvom
// razmjenom; prvo se makne pretplata. Nakon brisanja granica knjige u
// kanalu padne, pa se granica odbijenih zaboravi (i kad brisanje ne uspije),
// inače bi obrisano ispod nje izostalo kad se kanal opet zaprati. Brisanje
// koje je obrisalo verzije broji se i kao uvoz (zabiljeziUvoz): vlastiti
// spomenici (vlastitoUKnjizi) upišu se ispod granice knjige, a ponovno
// praćenje donese i verzije koje ovaj čvor prije nije imao, ispod granice
// odbijenih računala kojima šalje (granica_nakon_uvoza.go).
func (s *Service) PurgeChannel(ctx context.Context, kanal string) (Brisanje, error) {
	defer s.zaboraviOdbijene()
	b, err := s.brisanjeKanala(ctx, kanal, true)
	s.zabiljeziUvoz(b.Verzija, true)
	return b, err
}

// brisanjeKanala prebroji ili obriše tuđe u kanalu, a vlastito prebroji.
// Površina i knjiga mijenjaju se u jednoj transakciji. Zatim se zapisi
// nastali ovdje kojima su obrisane tuđe izmjene obnove iz knjige, a sadržaj,
// koji je u svojoj datoteci, briše se zadnji.
func (s *Service) brisanjeKanala(ctx context.Context, kanal string, obrisi bool) (Brisanje, error) {
	koraci, err := s.koraciZaKanal(ctx, kanal)
	if err != nil {
		return Brisanje{Kanal: kanal}, err
	}
	b := Brisanje{Kanal: kanal}
	var obnova []zapisKnjige
	err = s.uTransakciji(ctx, func(tx *sql.Tx) (err error) {
		obnova, err = s.brisanjeUBazi(ctx, tx, &b, koraci, obrisi)
		return err
	})
	if err != nil {
		return Brisanje{Kanal: kanal}, err
	}
	// dokumenti se brišu i kad obnova ne uspije: zapisi su već obrisani, a
	// dokumenti tih zapisa više nemaju čemu služiti
	return b, errors.Join(s.obnoviVlastite(ctx, obnova), s.brisanjeSadrzaja(ctx, &b, obrisi))
}

// koraciZaKanal vraća tablice površine kanala iz prijave brisanja; kanal
// pod pretplatom i kanal koji prijava ne briše (nepoznata vrsta) ne brišu se
func (s *Service) koraciZaKanal(ctx context.Context, kanal string) (KoraciKanala, error) {
	prati, err := s.pratiOvdje(ctx)
	if err != nil {
		return KoraciKanala{}, fmt.Errorf("Ništa nije obrisano: ne može se pročitati što ovo računalo prati: %w", err)
	}
	if prati(kanal) {
		return KoraciKanala{}, fmt.Errorf("Ništa nije obrisano: ovo računalo to još prati. Najprije makni pretplatu, a zatim obriši.")
	}
	koraci, brise := s.prijavaBrisanja().Za(kanal)
	if !brise {
		return KoraciKanala{}, errors.New("Ništa nije obrisano: ti se podaci s ovog računala ne brišu.")
	}
	return koraci, nil
}

// brisanjeUBazi prođe tablice kanala pa knjigu i zapis rupa. Knjiga ide
// zadnja, jer korak smije svoje retke naći po verziji u knjizi. Vraća
// zapise koje nakon brisanja treba obnoviti iz knjige.
func (s *Service) brisanjeUBazi(ctx context.Context, tx *sql.Tx, b *Brisanje, koraci KoraciKanala, obrisi bool) ([]zapisKnjige, error) {
	args := koraci.ArgumentiZa(b.Kanal, s.rec.Cvor())
	for _, k := range koraci.Koraci {
		obrisano, ostaje, err := k.izvedi(ctx, tx, args, obrisi)
		if err != nil {
			return nil, fmt.Errorf("brisanje kanala %s iz %s: %w", b.Kanal, k.Tablica, err)
		}
		b.Zapisa += obrisano
		b.OstajeZapisa += ostaje
	}
	neupisanih, obnova, err := s.vlastitoUKnjizi(ctx, tx, b.Kanal, obrisi)
	if err != nil {
		return nil, err
	}
	b.Verzija, b.OstajeVerzija, err = s.rec.PurgeChannel(ctx, tx, b.Kanal, obrisi)
	b.OstajeVerzija += neupisanih
	return obnova, errors.Join(err, obrisiRupeKanala(ctx, tx, b.Kanal, s.rec.Cvor(), obrisi))
}

// zapisKnjige je jedan zapis u knjizi: entitet i oznaka
type zapisKnjige struct{ entitet, id string }

// tudjiSpomeniciVlastitih su tuđi spomenici u kanalu koji brišu živu
// vlastitu verziju koju još ne pokriva vlastiti spomenik — i kad je nakon
// tuđeg brisanja pod istom oznakom napisana novija verzija. Uz svaki se
// čita prva valjana verzija iza njega, ako postoji, da vlastiti spomenik
// stane strogo između njih (ArchiveIzmedu) i nikad ne prestigne noviju
// verziju. U obzir idu samo verzije unutar ledger.OznakeGranice: neispravne
// ili buduće verzije primljene prije te provjere brisanje odnese bez
// spomenika.
const tudjiSpomeniciVlastitih = `SELECT z.entity, z.entity_id, z.payload, z.version_id,
	COALESCE((SELECT MIN(n.version_id) FROM record_versions n
	          WHERE n.entity = z.entity AND n.entity_id = z.entity_id
	            AND n.version_id > z.version_id
	            AND n.version_id GLOB @oblik AND n.version_id <= @najvisa), '')
	FROM record_versions z
	WHERE z.channel = @kanal AND z.archived = 1 AND z.node_id <> @cvor
	  AND z.version_id GLOB @oblik AND z.version_id <= @najvisa
	  AND EXISTS (SELECT 1 FROM record_versions o
	              WHERE o.entity = z.entity AND o.entity_id = z.entity_id
	                AND +o.node_id = @cvor AND o.archived = 0 AND o.version_id < z.version_id
	                AND NOT EXISTS (SELECT 1 FROM record_versions s
	                                WHERE s.entity = z.entity AND s.entity_id = z.entity_id
	                                  AND +s.node_id = @cvor AND s.archived = 1
	                                  AND s.version_id > o.version_id AND s.version_id < z.version_id))
	  AND NOT EXISTS (SELECT 1 FROM record_versions s
	                  WHERE s.entity = z.entity AND s.entity_id = z.entity_id
	                    AND +s.node_id = @cvor AND s.archived = 1
	                    AND s.version_id > z.version_id AND s.payload = z.payload)
	ORDER BY z.entity, z.entity_id, z.version_id`

// vlastitoUKnjizi priprema knjigu za brisanje tuđih verzija kanala. Svaki
// tuđi spomenik koji je obrisao živu vlastitu verziju dobiva vlastiti
// spomenik u istom kanalu, s istim sadržajem: tako obrisani nacrt ili
// bilješka ostaju obrisani i kad tuđi spomenik ode, a najveća vlastita
// verzija kanala ostaje u knjizi. Spomenik stoji u poretku odmah iza tuđeg
// i strogo ispred eventualne novije verzije (ArchiveIzmedu): ne može
// obrisati ono što je poslije nastalo ovdje ni na drugom računalu.
//
// Uz obrisi=false spomenici se samo prebroje i vraćaju kao neupisani, jer
// ih pregled broji među verzijama koje ostaju. Uz obrisi=true upišu se, pa
// ih brojanje vlastitih verzija već obuhvati, i vraćaju se zapisi koje
// nakon brisanja treba vratiti iz knjige (UpitObnove).
func (s *Service) vlastitoUKnjizi(ctx context.Context, tx *sql.Tx, kanal string, obrisi bool) (neupisanih int, obnova []zapisKnjige, err error) {
	args := []any{sql.Named("kanal", kanal), sql.Named("cvor", s.rec.Cvor())}
	oblik, najvisa := ledger.OznakeGranice(ledger.Sada())
	spomenici, err := s.spomeniciZaCuvanje(ctx, tx, kanal, oblik, najvisa)
	if err != nil || !obrisi {
		return len(spomenici), nil, err
	}
	for _, z := range spomenici {
		if _, err := s.rec.ArchiveIzmedu(ctx, tx, kanal, z.entitet, z.id, json.RawMessage(z.sadrzaj), z.verzija, z.sljedeca); err != nil {
			return 0, nil, err
		}
	}
	zapisi, err := citajZapise(ctx, tx, s.prijavaBrisanja().UpitObnove(), args, false)
	for _, z := range zapisi {
		obnova = append(obnova, z.zapisKnjige)
	}
	return 0, obnova, err
}

// spomeniciZaCuvanje skuplja tuđe spomenike u kanalu koje brisanje mora
// ponoviti vlastitim spomenicima: spomenike nad vlastitim verzijama i
// spomenike obrisanih roditelja uz živa vlastita djeca (VezeRoditelja).
func (s *Service) spomeniciZaCuvanje(ctx context.Context, tx *sql.Tx, kanal, oblik, najvisa string) ([]zapisSadrzajem, error) {
	args := []any{
		sql.Named("kanal", kanal), sql.Named("cvor", s.rec.Cvor()),
		sql.Named("oblik", oblik), sql.Named("najvisa", najvisa),
	}
	spomenici, err := citajZapise(ctx, tx, tudjiSpomeniciVlastitih, args, true)
	if err != nil {
		return nil, err
	}
	roditelji, err := s.tudjiSpomeniciRoditelja(ctx, tx, kanal, oblik, najvisa, spomenici)
	if err != nil {
		return nil, err
	}
	return append(spomenici, roditelji...), nil
}

// tudjiSpomeniciRoditelja nalazi tuđe spomenike obrisanih roditelja u kanalu
// kojima na ovom računalu pripada živo vlastito dijete iz VezeRoditelja.
func (s *Service) tudjiSpomeniciRoditelja(ctx context.Context, tx *sql.Tx, kanal, oblik, najvisa string, vec []zapisSadrzajem) ([]zapisSadrzajem, error) {
	veze := s.prijavaBrisanja().VezeRoditelja
	if len(veze) == 0 {
		return nil, nil
	}
	kandidati, err := s.roditeljiVlastiteDjece(ctx, tx, kanal, oblik, najvisa, veze)
	if err != nil || len(kandidati) == 0 {
		return nil, err
	}
	imaVec := skupZapisa(vec)
	var out []zapisSadrzajem
	for _, r := range kandidati {
		if imaVec[r] {
			continue
		}
		z, ok, err := s.tudjiSpomenikRoditelja(ctx, tx, kanal, oblik, najvisa, r)
		if err != nil {
			return nil, err
		}
		if ok {
			out = append(out, z)
		}
	}
	return out, nil
}

// skupZapisa slaže skup već izabranih zapisa knjige da se isti roditelj ne
// obradi dvaput.
func skupZapisa(vec []zapisSadrzajem) map[zapisKnjige]bool {
	out := make(map[zapisKnjige]bool, len(vec))
	for _, z := range vec {
		out[z.zapisKnjige] = true
	}
	return out
}

// roditeljiVlastiteDjece vraća jedinstvene roditelje živih vlastitih zapisa
// djece u kanalu prema zadanim vezama, poredane po entitetu i oznaci.
func (s *Service) roditeljiVlastiteDjece(ctx context.Context, tx *sql.Tx, kanal, oblik, najvisa string, veze []VezaRoditelja) ([]zapisKnjige, error) {
	poDjetetu := map[string][]VezaRoditelja{}
	var entiteti []string
	for _, v := range veze {
		if len(poDjetetu[v.Dijete]) == 0 {
			entiteti = append(entiteti, "'"+strings.ReplaceAll(v.Dijete, "'", "''")+"'")
		}
		poDjetetu[v.Dijete] = append(poDjetetu[v.Dijete], v)
	}
	upit := `SELECT r.entity, r.payload FROM record_versions r
		WHERE r.node_id = @cvor AND r.channel = @kanal AND r.archived = 0
		  AND r.entity IN (` + strings.Join(entiteti, ", ") + `)
		  AND NOT EXISTS (SELECT 1 FROM record_versions a
		                  WHERE a.entity = r.entity AND a.entity_id = r.entity_id
		                    AND a.archived = 1 AND a.version_id > r.version_id
		                    AND a.version_id GLOB @oblik AND a.version_id <= @najvisa)`
	rows, err := tx.QueryContext(ctx, upit,
		sql.Named("cvor", s.rec.Cvor()), sql.Named("kanal", kanal),
		sql.Named("oblik", oblik), sql.Named("najvisa", najvisa))
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	return procitajRoditeljeDjece(rows, poDjetetu)
}

// procitajRoditeljeDjece iz redaka živih vlastitih verzija djece izdvaja
// jedinstvene roditelje (entitet i oznaku), poredane radi stalnog redoslijeda.
func procitajRoditeljeDjece(rows *sql.Rows, poDjetetu map[string][]VezaRoditelja) ([]zapisKnjige, error) {
	vidjeni := map[zapisKnjige]bool{}
	var out []zapisKnjige
	for rows.Next() {
		var entitet, sadrzaj string
		if err := rows.Scan(&entitet, &sadrzaj); err != nil {
			return nil, err
		}
		for _, r := range roditeljiIzSadrzaja(sadrzaj, poDjetetu[entitet]) {
			if !vidjeni[r] {
				vidjeni[r] = true
				out = append(out, r)
			}
		}
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].entitet != out[j].entitet {
			return out[i].entitet < out[j].entitet
		}
		return out[i].id < out[j].id
	})
	return out, rows.Err()
}

// roditeljiIzSadrzaja čita oznake roditelja iz JSON sadržaja verzije djeteta.
func roditeljiIzSadrzaja(sadrzaj string, veze []VezaRoditelja) []zapisKnjige {
	var polja map[string]json.RawMessage
	if json.Unmarshal([]byte(sadrzaj), &polja) != nil {
		return nil
	}
	var out []zapisKnjige
	for _, v := range veze {
		var id string
		if json.Unmarshal(polja[v.Stupac], &id) == nil && id != "" {
			out = append(out, zapisKnjige{entitet: v.Roditelj, id: id})
		}
	}
	return out
}

// roditeljNaPovrsini javlja postoji li roditelj r još uvijek na površini.
func roditeljNaPovrsini(ctx context.Context, tx *sql.Tx, r zapisKnjige) (bool, error) {
	var ziv bool
	err := tx.QueryRowContext(ctx, `SELECT EXISTS (SELECT 1 FROM `+r.entitet+` WHERE id = ?)`, r.id).Scan(&ziv)
	return ziv, err
}

// tudjiSpomenikRoditelja vraća najnoviji valjani tuđi spomenik roditelja u
// kanalu kad roditelja više nema na površini; inače false.
func (s *Service) tudjiSpomenikRoditelja(ctx context.Context, tx *sql.Tx, kanal, oblik, najvisa string, r zapisKnjige) (zapisSadrzajem, bool, error) {
	if ziv, err := roditeljNaPovrsini(ctx, tx, r); err != nil || ziv {
		return zapisSadrzajem{}, false, err
	}
	var ch, nodeID string
	var arhiviran bool
	z := zapisSadrzajem{zapisKnjige: r}
	err := tx.QueryRowContext(ctx, `SELECT z.channel, z.node_id, z.archived, z.payload, z.version_id,
		COALESCE((SELECT MIN(n.version_id) FROM record_versions n
		          WHERE n.entity = z.entity AND n.entity_id = z.entity_id
		            AND n.version_id > z.version_id
		            AND n.version_id GLOB @oblik AND n.version_id <= @najvisa), '')
		FROM record_versions z
		WHERE z.entity = @entitet AND z.entity_id = @id
		  AND z.version_id GLOB @oblik AND z.version_id <= @najvisa
		ORDER BY z.version_id DESC LIMIT 1`,
		sql.Named("entitet", r.entitet), sql.Named("id", r.id),
		sql.Named("oblik", oblik), sql.Named("najvisa", najvisa)).Scan(&ch, &nodeID, &arhiviran, &z.sadrzaj, &z.verzija, &z.sljedeca)
	if errors.Is(err, sql.ErrNoRows) {
		return zapisSadrzajem{}, false, nil
	}
	if err != nil {
		return zapisSadrzajem{}, false, err
	}
	return z, arhiviran && ch == kanal && nodeID != s.rec.Cvor(), nil
}

// zapisSadrzajem je zapis knjige s pročitanim sadržajem, oznakom verzije i
// eventualnom prvom valjanom verzijom iza nje
type zapisSadrzajem struct {
	zapisKnjige
	sadrzaj, verzija, sljedeca string
}

// citajZapise pročita zapise upita; sSadrzajem kaže da upit vraća i sadržaj,
// oznaku verzije i prvu verziju iza nje
func citajZapise(ctx context.Context, tx *sql.Tx, upit string, args []any, sSadrzajem bool) ([]zapisSadrzajem, error) {
	rows, err := tx.QueryContext(ctx, upit, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []zapisSadrzajem
	for rows.Next() {
		var z zapisSadrzajem
		polja := []any{&z.entitet, &z.id}
		if sSadrzajem {
			polja = append(polja, &z.sadrzaj, &z.verzija, &z.sljedeca)
		}
		if err := rows.Scan(polja...); err != nil {
			return nil, err
		}
		out = append(out, z)
	}
	return out, rows.Err()
}

// obnoviVlastite vrati na površinu zadnju verziju zapisa kojima je brisanje
// odnijelo tuđe izmjene: nakon brisanja to je vlastita verzija ili vlastiti
// spomenik. Primjena je ista kao za primljeno (OnApplied), pa i isto što
// pokretanje programa učini iz knjige, samo odmah.
func (s *Service) obnoviVlastite(ctx context.Context, zapisi []zapisKnjige) error {
	if len(zapisi) == 0 || s.onApplied == nil {
		return nil
	}
	verzije := make([]ledger.Version, 0, len(zapisi))
	for _, z := range zapisi {
		v, err := s.rec.Latest(ctx, z.entitet, z.id)
		if err != nil {
			return fmt.Errorf(porukaObnove, err)
		}
		verzije = append(verzije, *v)
	}
	if err := s.onApplied(ctx, verzije); err != nil {
		return fmt.Errorf(porukaObnove, err)
	}
	return nil
}

// porukaObnove: tuđi zapisi su obrisani, a površina se nije dala obnoviti
const porukaObnove = "Obrisani su zapisi koji su stigli s drugih računala, ali zapisi nastali na ovom računalu nisu se mogli vratiti na stanje napisano ovdje. Ponovno pokreni program, pa će se vratiti. (%w)"

// porukaDokumenata: tuđi zapisi su obrisani, a dokumenti nisu
const porukaDokumenata = "Obrisani su zapisi koji su stigli s drugih računala, ali njihovi dokumenti nisu. Pokušaj ponovno obrisati s računala. (%w)"

// brisanjeSadrzaja prebroji ili obriše dokumente kanala u spremištu.
// Dokument koji treba zapisu koji ostaje ne briše se (trebaZapisuKojiOstaje).
func (s *Service) brisanjeSadrzaja(ctx context.Context, b *Brisanje, obrisi bool) error {
	sp := s.spremisteSadrzaja()
	if sp == nil {
		return nil
	}
	pregled := sp.PregledKanala
	if obrisi {
		pregled = sp.ObrisiKanal
	}
	k, err := pregled(ctx, b.Kanal, s.trebaZapisuKojiOstaje)
	b.Dokumenata, b.Bajtova, b.OstajeDokumenata = k.Obrisano, k.Bajtova, k.Ostaje
	if err != nil && obrisi {
		return fmt.Errorf(porukaDokumenata, err)
	}
	return err
}

// trebaZapisuKojiOstaje javlja treba li dokument zapisu koji nakon
// brisanja kanala ostaje na ovom računalu. Nakon brisanja zapis stoji po
// vlastitim verzijama (i vlastitim spomenicima koji ponavljaju tuđe
// brisanje), pa dokument treba ako ga spominje neka vlastita verzija, a
// najnovija među vlastitim verzijama i valjanim tuđim spomenicima je živa.
// Odgovor je isti prije i poslije brisanja, pa pregled i brisanje broje
// iste dokumente.
func (s *Service) trebaZapisuKojiOstaje(ctx context.Context, otisak, entitet, id string) (bool, error) {
	var treba bool
	oblik, najvisa := ledger.OznakeGranice(ledger.Sada())
	err := s.db.QueryRowContext(ctx, dokumentZapisaKojiOstaje, sql.Named("otisak", otisak), sql.Named("entitet", entitet),
		sql.Named("id", id), sql.Named("cvor", s.rec.Cvor()), sql.Named("oblik", oblik), sql.Named("najvisa", najvisa)).Scan(&treba)
	return treba, err
}

// dokumentZapisaKojiOstaje: vlastita verzija spominje otisak, a najnovija
// verzija među vlastitim verzijama i valjanim tuđim spomenicima je živa
const dokumentZapisaKojiOstaje = `SELECT EXISTS (SELECT 1 FROM record_versions
	    WHERE entity = @entitet AND entity_id = @id AND +node_id = @cvor AND instr(payload, @otisak) > 0)
	AND COALESCE((SELECT archived = 0 FROM record_versions
	    WHERE entity = @entitet AND entity_id = @id
	      AND (+node_id = @cvor OR (archived = 1 AND version_id GLOB @oblik AND version_id <= @najvisa))
	    ORDER BY version_id DESC LIMIT 1), 0)`

// izvedi prebroji ili obriše tuđe retke kanala i prebroji vlastite. Brisanje
// i brojanje dijele isti uvjet.
func (k KorakBrisanja) izvedi(ctx context.Context, tx *sql.Tx, args []any, obrisi bool) (obrisano, ostaje int, err error) {
	if !obrisi {
		return k.prebroji(ctx, tx, args)
	}
	u := k.Upiti()
	obrisano, err = obrisiRetke(ctx, tx, u.Brisanje, args)
	if err != nil {
		return 0, 0, err
	}
	err = tx.QueryRowContext(ctx, u.Ostaje, args...).Scan(&ostaje)
	return obrisano, ostaje, err
}

// prebroji prebroji tuđe i vlastite retke kanala u jednom prolazu, za
// pregled prije brisanja. Uvjet ostaje (npr. traženje vlastite verzije u
// knjizi za svaki redak) tako se računa jednom po retku, a ne
// dvaput, kao u dva zasebna upita. Brojke su iste: uvjet je logički izraz
// (0, 1 ili NULL), a redak s uvjetom NULL ne broji se ni u jedne.
func (k KorakBrisanja) prebroji(ctx context.Context, tx *sql.Tx, args []any) (tudjih, vlastitih int, err error) {
	rows, err := tx.QueryContext(ctx, k.Upiti().Pregled, args...)
	if err != nil {
		return 0, 0, err
	}
	defer rows.Close()
	for rows.Next() {
		var o sql.NullInt64
		var n int
		if err := rows.Scan(&o, &n); err != nil {
			return 0, 0, err
		}
		switch {
		case !o.Valid:
		case o.Int64 != 0:
			vlastitih += n
		default:
			tudjih += n
		}
	}
	return tudjih, vlastitih, rows.Err()
}

// obrisiRetke izvrši brisanje i vrati koliko je redaka obrisano
func obrisiRetke(ctx context.Context, tx *sql.Tx, upit string, args []any) (int, error) {
	res, err := tx.ExecContext(ctx, upit, args...)
	if err != nil {
		return 0, err
	}
	n, err := res.RowsAffected()
	return int(n), err
}
