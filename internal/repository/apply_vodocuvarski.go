package repository

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"slices"
	"sort"
	"time"

	"gocop/internal/ledger"
	"gocop/internal/models"
)

// Primjena verzija dnevnog lista vodočuvara (Odluke (8. 10. 2026.),
// pitanje 7). Nov list ima oznaku izvedenu iz osobe i dana, pa dva čvora
// koja su bez veze pisala list iste osobe za isti dan pišu isti zapis:
// razmjena vidi jedan list u dvije verzije. Površina se zato ne slaže samo
// iz zadnje verzije, nego iz cijele povijesti zapisa:
//
//   - verzija koju je kasnija verzija zamijenila znajući za nju (pokriva)
//     više ne vrijedi; brisanje nacrta tako odnosi samo ono što je čvor
//     koji briše znao, a nacrt i bilješka s drugog čvora za koje nije znao
//     ostaju; od nacrta s bilješkom za koju nije znalo ostaje bilješka, bez
//     vodočuvarova teksta koji je brisanje vidjelo
//     (apply_vodocuvarski_brisanje.go);
//   - predan list uvijek ima prednost pred nacrtom s drugog čvora, i pred
//     brisanjem nacrta; kad je list predan na dva čvora, oba potpisa ostaju
//     (apply_vodocuvarski_dvojnici.go);
//   - list prenesen iz ranije evidencije vrijedi kao predan: ima prednost
//     pred nacrtom i brisanjem nacrta, a obilasci koje je uvoz prenio ostaju
//     i na predanom listu (apply_vodocuvarski_preneseni.go);
//   - od nacrta vrijedi onaj s najnovijim vodočuvarovim upisom
//     (models.VodocuvarskiList.NapisanoAt), a od dva jednaka zadnji: nacrt
//     koji je nastao bez vodočuvarova upisa (rukovoditeljev „Upiši”, akt o
//     obrani, objava prijave na čvoru koji vodočuvarov list još nema) ne
//     prepisuje njegov tekst;
//   - bilješke rukovoditelja (upisi) i prijave iz druge verzije ne gube se:
//     listu se dodaju upisi i prijave svih verzija koje vrijede; isto vrijedi
//     za ovjeru i parafe predanog lista, koje se ne povlače;
//   - ne gubi se ni redni broj: nacrt bez broja (spremljen dok njegov dan
//     nije počeo) dobiva broj koji list ima u drugoj verziji koja vrijedi.
//
// Ishod ovisi samo o skupu verzija, a ne o redoslijedu kojim su stigle, pa
// svi čvorovi s istim verzijama pokazuju isti list. Čvor starijeg programa
// (0.0.34) i dalje pokazuje zadnju verziju.

// verzijaLista je jedna verzija lista iz knjige, s čvorom koji ju je upisao
type verzijaLista struct {
	arhivirana    bool
	list          models.VodocuvarskiList
	cvor          string // čvor koji je verziju upisao
	verzija       string // oznaka verzije, redom nastanka na čvoru
	kanal         string
	zamijenila    string // oznaka verzije na površini kad je ova nastala (supersedes)
	tekstZastario bool   // druga verzija u povijesti zamijenila je ovaj vodočuvarov tekst
}

// vodocuvarskiIzPovijesti upisuje list složen iz povijesti; i vrijeme
// nastanka je iz verzije koja vrijedi, da svi čvorovi pokažu isti list
const vodocuvarskiIzPovijesti = vodocuvarskiUpsert + `, created_at = excluded.created_at`

// primijeniListIzPovijesti slaže površinu lista iz svih njegovih verzija u
// knjizi, unutar transakcije primjene. Zapis bez ijedne verzije koja ulazi u
// list površinu ne dira, jer pod njegovom oznakom može stajati drugi predani
// list, složen iz drugog zapisa (upisiDvojnika); miče se samo redak s
// vremenom koje se ne da pročitati (makniNecitljivList).
func primijeniListIzPovijesti(ctx context.Context, tx *sql.Tx, id string) error {
	verzije, err := verzijeListaTx(ctx, tx, id)
	if err != nil {
		return err
	}
	if len(verzije) == 0 {
		return makniNecitljivList(ctx, tx, id)
	}
	s := slozi(id, verzije)
	if err := upisiSlozeni(ctx, tx, id, s.glavni); err != nil {
		return err
	}
	if err := upisiDvojnike(ctx, tx, id, s); err != nil {
		return err
	}
	primiPrilogeSlozenih(ctx, s)
	return izvorniciPotpisa(ctx, tx, id, s)
}

// necitljivList je uvjet za list na površini kojem se neko vrijeme ne da
// pročitati; stupac bez vremena (NULL) se ne broji
var necitljivList = necitljivo([]string{"datum", "napisano_at", "predano_at", "potvrdeno_at", "created_at", "updated_at"})

// makniNecitljivList briše list s površine ako mu se neko vrijeme ne da
// pročitati. Upisao ga je program koji vremena nije provjeravao, a dok je
// tu, ne da se pročitati ni popis listova ni spremiti list za taj dan.
func makniNecitljivList(ctx context.Context, tx *sql.Tx, id string) error {
	_, err := tx.ExecContext(ctx, `DELETE FROM vodocuvarski_listovi WHERE id = ? AND `+necitljivList, id)
	return err
}

// izvorniciPotpisa slaže iznova izvornike zapisa koji drži više potpisa:
// kad se promijeni koji je potpis glavni list, izvornik ide za svojim
// potpisom (apply_vodocuvarski_izvornici.go). Zapis s jednim potpisom
// izvornike ne dira; njih slaže primjena izvornika.
func izvorniciPotpisa(ctx context.Context, tx *sql.Tx, id string, s slozeniListovi) error {
	if len(s.potpisi) < 2 {
		return nil
	}
	return primijeniIzvornike(ctx, tx, id, s)
}

// upisiSlozeni upisuje list složen iz povijesti na površinu pod oznakom; bez
// lista ga s površine briše
func upisiSlozeni(ctx context.Context, tx *sql.Tx, id string, l *models.VodocuvarskiList) error {
	if l == nil {
		_, err := tx.ExecContext(ctx, `DELETE FROM vodocuvarski_listovi WHERE id = ?`, id)
		return err
	}
	_, err := tx.ExecContext(ctx, vodocuvarskiIzPovijesti, vodocuvarskiArgs(l)...)
	return err
}

// greskaVerzijeLista: neka verzija lista nema sadržaj koji se da pročitati
type greskaVerzijeLista struct {
	id  string
	err error
}

func (g greskaVerzijeLista) Error() string { return fmt.Sprintf("verzija lista %s: %v", g.id, g.err) }

func (g greskaVerzijeLista) Unwrap() error { return g.err }

// verzijeListaTx čita sve verzije lista iz knjige, od najstarije, bez žive
// verzije koja u sadržaju nosi list druge oznake (listPodOznakom) ili
// vrijeme koje baza ne zna pročitati (vremenaIspravna)
func verzijeListaTx(ctx context.Context, tx *sql.Tx, id string) ([]verzijaLista, error) {
	rows, err := tx.QueryContext(ctx, `SELECT archived, payload, node_id, version_id, channel, COALESCE(supersedes, '') FROM record_versions
		WHERE entity = ? AND entity_id = ? AND `+ledger.UvjetVremena("created_at")+` ORDER BY version_id`, EntityVodocuvarski, id)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []verzijaLista
	for rows.Next() {
		var arhivirana int
		var payload string
		var v verzijaLista
		if err := rows.Scan(&arhivirana, &payload, &v.cvor, &v.verzija, &v.kanal, &v.zamijenila); err != nil {
			return nil, err
		}
		v.arhivirana = arhivirana != 0
		if err := json.Unmarshal([]byte(payload), &v.list); err != nil {
			return nil, greskaVerzijeLista{id, err}
		}
		s := sadrzajZapisa{oznaka: v.list.ID, vremena: vremenaIspravna(&v.list)}
		if v.arhivirana || ulaziUSlaganje(verzijaZaDnevnik(EntityVodocuvarski, id, v.cvor, v.verzija), s, listPodOznakom(id, v.list)) {
			out = append(out, v)
		}
	}
	return out, rows.Err()
}

// spojiVerzijeLista vraća list kakav vrijedi po verzijama, od najstarije,
// kad su sve verzije jedan list; nil kad lista na površini nema (nijedne
// verzije, ili su sve obrisane)
func spojiVerzijeLista(verzije []verzijaLista) *models.VodocuvarskiList {
	return spojiZive(ziveVerzije(verzije))
}

// spojiZive slaže list iz verzija koje vrijede: osnova je verzija koja
// vrijedi, uz upise i prijave svih i broj koji je list dobio; nil kad
// verzija nema
func spojiZive(zive []verzijaLista) *models.VodocuvarskiList {
	if len(zive) == 0 {
		return nil
	}
	l := zive[vrijediVerzija(zive)].list
	upisi, prijave := dodaciVerzija(zive)
	l.Upisi = spojiUpise(l.Upisi, upisi)
	l.Prijave = spojiPrijave(l.Prijave, prijave)
	l.Parafe = parafeVerzija(l.Parafe, zive)
	ovjeraIzVerzija(&l, zive)
	l.Zadaci, l.Prilozi = obilasciPrenesenih(l, zive)
	l.Broj = brojIzVerzija(l.Broj, zive)
	return &l
}

// brojIzVerzija je redni broj lista složenog iz verzija: broj verzije koja
// vrijedi, a kad ga ona nema (nacrt spremljen dok njegov dan još nije
// počeo), najmanji broj koji list ima u nekoj drugoj verziji koja vrijedi.
// Broj koji je list dobio na jednom čvoru tako se ne gubi kad vrijedi
// kasniji nacrt s drugog čvora, spremljen prije nego što je dan počeo.
func brojIzVerzija(broj int, zive []verzijaLista) int {
	if broj != 0 {
		return broj
	}
	for _, v := range zive {
		if b := v.list.Broj; b > 0 && (broj == 0 || b < broj) {
			broj = b
		}
	}
	return broj
}

// ziveVerzije su verzije lista koje vrijede: nisu brisanje i nijedna
// kasnija verzija ih ne pokriva; od verzije koju je kasnije brisanje nacrta
// vidjelo, a nije je pokrilo, vrijedi ono za što ono nije znalo
// (apply_vodocuvarski_brisanje.go)
func ziveVerzije(verzije []verzijaLista) []verzijaLista {
	verzije = oznaciZastarjeliTekst(verzije)
	var out []verzijaLista
	for i, v := range verzije {
		if v.arhivirana || pokrivenaKasnijom(verzije, i) {
			continue
		}
		if o, ostaje := ostatakNakonBrisanja(verzije, i); ostaje {
			out = append(out, o)
		}
	}
	return out
}

// pokrivenaKasnijom javlja pokriva li i-tu verziju neka kasnija
func pokrivenaKasnijom(verzije []verzijaLista, i int) bool {
	for _, w := range verzije[i+1:] {
		if pokriva(w, verzije[i]) {
			return true
		}
	}
	return false
}

// pokriva javlja je li kasnija verzija w (i brisanje) nastala znajući za
// verziju v: ima sve njezine bilješke, prijave, ovjeru i parafe, a
// vodočuvarov upis nije joj stariji. Predan list pokriva samo verzija istog
// potpisa (ovjera, parafa, upis na predan list), a prenesen list samo
// prenesen list s njegovim obilascima; nikad nacrt ni brisanje nacrta
// (smijePokriti).
func pokriva(w, v verzijaLista) bool {
	if !smijePokriti(w.list, v.list) {
		return false
	}
	return tekstNijeNoviji(v, w) && imaDodatke(w.list, v.list)
}

// imaDodatke javlja ima li list w sve što je na list v upisano mimo
// vodočuvarova obrasca: bilješke rukovoditelja, prijave, ovjeru i parafe
func imaDodatke(w, v models.VodocuvarskiList) bool {
	return imaUpise(w.Upisi, v.Upisi) && imaPrijave(w.Prijave, v.Prijave) && (!v.Potvrden() || w.Potvrden()) && imaSve(w.Parafe, v.Parafe, oznakaParafe)
}

// oznakaParafe prepoznaje istu parafu u dvije verzije: osoba parafira list
// jednom
func oznakaParafe(p models.Parafa) string { return p.UserID }

// parafeVerzija su parafe lista uz parafe osoba iz drugih verzija koje
// vrijede, a kojih na njemu nema; kad je nešto dodano, slažu se po vremenu
func parafeVerzija(parafe []models.Parafa, zive []verzijaLista) []models.Parafa {
	out := parafe
	for _, v := range zive {
		out = dodajNove(out, v.list.Parafe, oznakaParafe)
	}
	if len(out) != len(parafe) {
		sort.SliceStable(out, func(a, b int) bool { return out[a].Kad.Before(out[b].Kad) })
	}
	return out
}

// ovjeraIzVerzija daje listu bez ovjere ovjeru zadnje ovjerene verzije koja
// vrijedi: ovjera se ne povlači, pa ostaje i kad kasniju verziju istog
// potpisa upiše čvor koji za nju nije znao
func ovjeraIzVerzija(l *models.VodocuvarskiList, zive []verzijaLista) {
	if l.Potvrden() {
		return
	}
	for _, v := range zive {
		if o := v.list; o.Potvrden() {
			l.PotvrdioID, l.Potvrdio, l.PotvrdenoAt = o.PotvrdioID, o.Potvrdio, o.PotvrdenoAt
		}
	}
}

// istiPotpis javlja jesu li oba lista predana istim potpisom vodočuvara
func istiPotpis(a, b models.VodocuvarskiList) bool {
	return a.Predan() && b.Predan() && a.PredanoAt.Equal(*b.PredanoAt)
}

// imaUpise javlja jesu li svi upisi drugi i među upisima
func imaUpise(upisi, drugi []models.UpisRukovoditelja) bool {
	return len(bezPoznatihUpisa(drugi, upisi)) == 0
}

// imaPrijave javlja jesu li sve prijave drugi i među prijavama
func imaPrijave(prijave, drugi []models.PrijavaNaListu) bool {
	ima := map[string]bool{}
	for _, p := range prijave {
		ima[p.ID] = true
	}
	for _, p := range drugi {
		if !ima[p.ID] {
			return false
		}
	}
	return true
}

// vrijediVerzija je indeks verzije koja vrijedi među verzijama koje vrijede
// (imaPrednost); -1 kad verzija nema
func vrijediVerzija(verzije []verzijaLista) int {
	vrijedi := -1
	for i, v := range verzije {
		if vrijedi < 0 || imaPrednost(v, verzije[vrijedi]) {
			vrijedi = i
		}
	}
	return vrijedi
}

// imaPrednost javlja vrijedi li kasnija verzija v umjesto dosad vrijedeće
// w: predan list pred prenesenim i nacrtom, prenesen pred nacrtom, a nacrt
// nikad pred zaključenim (prednostVerzije); od dva predana kasniji; od dva
// nacrta (i dva prenesena) onaj čiji vodočuvarov upis nije stariji
func imaPrednost(v, w verzijaLista) bool {
	if a, b := prednostVerzije(v.list), prednostVerzije(w.list); a != b || a == prednostPredanog {
		return a >= b
	}
	if zastarjeliRazlikuje(v, w) {
		return !v.tekstZastario
	}
	return !napisano(v.list).Before(napisano(w.list))
}

// napisano je trenutak vodočuvarova upisa; nula kad ga verzija nema
func napisano(l models.VodocuvarskiList) time.Time {
	if l.NapisanoAt == nil {
		return time.Time{}
	}
	return *l.NapisanoAt
}

// dodaciVerzija su upisi rukovoditelja i prijave iz svih verzija
func dodaciVerzija(verzije []verzijaLista) ([]models.UpisRukovoditelja, []models.PrijavaNaListu) {
	var upisi []models.UpisRukovoditelja
	var prijave []models.PrijavaNaListu
	for _, v := range verzije {
		upisi = append(upisi, v.list.Upisi...)
		prijave = append(prijave, v.list.Prijave...)
	}
	return upisi, prijave
}

// spojiPrijave dodaje prijavama lista prijave iz drugih verzija kojih na
// njemu nema, po oznaci prijave; kad je nešto dodano, slažu se po vremenu
func spojiPrijave(prijave, drugi []models.PrijavaNaListu) []models.PrijavaNaListu {
	ima := map[string]bool{}
	for _, p := range prijave {
		ima[p.ID] = true
	}
	out := append([]models.PrijavaNaListu(nil), prijave...)
	for _, p := range drugi {
		if !ima[p.ID] {
			ima[p.ID] = true
			out = append(out, p)
		}
	}
	if len(out) == len(prijave) {
		return prijave
	}
	sort.SliceStable(out, func(a, b int) bool { return out[a].Kad.Before(out[b].Kad) })
	return out
}

// spojiUpise dodaje upisima lista upise iz drugih verzija kojih na njemu
// nema. Kad je nešto dodano, upisi se slažu po vremenu upisa.
func spojiUpise(upisi, drugi []models.UpisRukovoditelja) []models.UpisRukovoditelja {
	novi := bezPoznatihUpisa(drugi, upisi)
	if len(novi) == 0 {
		return upisi
	}
	out := append(append([]models.UpisRukovoditelja(nil), upisi...), novi...)
	sort.SliceStable(out, func(a, b int) bool { return out[a].Kad.Before(out[b].Kad) })
	return out
}

// bezPoznatihUpisa su upisi popisa kojih nema među poznatima, svaki jednom
func bezPoznatihUpisa(popis, poznati []models.UpisRukovoditelja) []models.UpisRukovoditelja {
	ima := skupUpisa{}
	for _, u := range poznati {
		ima.dodaj(u)
	}
	var out []models.UpisRukovoditelja
	for _, u := range popis {
		if !ima.sadrzi(u) {
			out = append(out, u)
		}
		ima.dodaj(u)
	}
	return out
}

// skupUpisa pamti upise u list po kljuceviUpisa
type skupUpisa map[string]bool

func (s skupUpisa) dodaj(u models.UpisRukovoditelja) {
	for _, k := range kljuceviUpisa(u) {
		s[k] = true
	}
}

func (s skupUpisa) sadrzi(u models.UpisRukovoditelja) bool {
	return slices.ContainsFunc(kljuceviUpisa(u), func(k string) bool { return s[k] })
}

// kljuceviUpisa prepoznaju isti upis u dvije verzije lista: ista osoba,
// vrijeme i tekst, ili ista oznaka obrasca. Vrijedi i jedno i drugo, jer
// oznaka nestane kad list spremi starija verzija programa.
func kljuceviUpisa(u models.UpisRukovoditelja) []string {
	kljucevi := []string{u.UserID + "|" + u.Kad.UTC().Format(time.RFC3339Nano) + "|" + u.Tekst}
	if u.Oznaka != "" {
		kljucevi = append(kljucevi, u.Oznaka)
	}
	return kljucevi
}
