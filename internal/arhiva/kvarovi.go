package arhiva

import (
	"bytes"
	"database/sql"
	"encoding/csv"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strconv"
	"strings"
	"time"
)

// Popis kvarova drži odsječke nizova za koje se zna da su krivi: zaglavljeno
// mjerilo, mjerilo koje je nasjelo pri maloj vodi, pomak, zanošenje, ispadi.
// Takvi retci ostaju u izvornoj datoteci, kakvu je izvor dao, a gradnja ih
// sama odvaja u zaseban niz istog izvora s nastavkom -kvar. Taj izvor ulazi
// isključen, pa kriva vrijednost ne stiže u spojeni niz, a ipak se ne gubi.
//
// Prije su se krivi retci ručno selili u zasebnu datoteku. Svaki novi uvoz
// telemetrije s letva.voda.hr napiše datoteku iznova, cijelu, i kvar bi se
// tiho vratio. Popis vrijedi bez obzira na to koliko se puta podaci uvezu.
const datotekaKvarova = "kvarovi.csv"

// datotekaKvarovaPrograma je popis kvarova koji piše sam program, a ne
// čovjek (Odluke (19. 12. 2026.)): sati pod ručnom oznakom kvara mjernog
// uređaja i sati kvara koji je potvrdila susjedna letva. Gradnja ga čita uz
// ručni popis, istim pravilima i u isti niz -kvar. Ručno se ne uređuje:
// program ga piše iznova, a ručni kvar ide u kvarovi.csv.
const datotekaKvarovaPrograma = "kvarovi-programa.csv"

// pravilo je jedan redak popisa kvarova. Vremena su u sekundama UTC-a, uključivo; nula
// znači da s te strane granice nema. Najmanje i najviše suzuju odsječak na
// vrijednosti u tom rasponu — tako se hvata ispad poput 1550 cm na Belišću,
// koji se ponavlja svake zime, a ne zna se unaprijed kada.
type pravilo struct {
	izvor, velicina   string
	od, do            int64
	najmanje, najvise *float64
}

// nastavakKvara je oznaka izvora u koji se kriv redak odvaja.
const nastavakKvara = "-kvar"

func jeKvar(izvor string) bool { return strings.HasSuffix(izvor, nastavakKvara) }

// JeKvar javlja je li izvor niz sati mjernog uređaja u kvaru (-kvar).
func JeKvar(izvor string) bool { return jeKvar(izvor) }

// Kvarni je izvor u koji se odvajaju krivi retci izvora.
func Kvarni(izvor string) string { return izvor + nastavakKvara }

// pogada javlja pripada li zapis ovom kvaru.
func (k pravilo) pogada(z zapis) bool {
	return uGranicama(k.od, z.t, k.do) && uRasponu(k.najmanje, z.v, k.najvise)
}

// uGranicama: nula znači da s te strane granice nema.
func uGranicama(od, t, do int64) bool {
	return (od == 0 || t >= od) && (do == 0 || t <= do)
}

func uRasponu(najmanje *float64, v float64, najvise *float64) bool {
	return (najmanje == nil || v >= *najmanje) && (najvise == nil || v <= *najvise)
}

// odvojiKvarove vraća zapise niza koji nisu u popisu kvarova, a one koji
// jesu dodaje u n.losi. Niz -kvar se ne dijeli dalje.
func odvojiKvarove(n *niz, z []zapis) []zapis {
	moja := pravilaNiza(n)
	if len(moja) == 0 && len(n.kvarniVodostaj) == 0 {
		return z
	}
	dobri := z[:0:0]
	for _, x := range z {
		if n.kvarniVodostaj[x.t] || slices.ContainsFunc(moja, func(k pravilo) bool { return k.pogada(x) }) {
			n.losi = append(n.losi, x)
		} else {
			dobri = append(dobri, x)
		}
	}
	return dobri
}

// protokIzVodostaja javlja zna li se u kodu da izvor daje protok iz vodostaja
// istog uređaja ili krivuljom iz tog vodostaja, bez miješanja sa službenim
// uvezenim nizovima.
func protokIzVodostaja(izvor string) bool {
	if jeKvar(izvor) || JeIspravljeno(izvor) {
		return false
	}
	return slices.Contains([]string{"hv-uzivo", "mletva-uzivo", "geolux"}, izvor) ||
		strings.HasPrefix(izvor, "geolux-")
}

// pratiKvarVodostaja javlja gubi li niz protoka sat u kojem je popis
// kvarova izbacio vodostaj istog izvora.
func pratiKvarVodostaja(n *niz) bool {
	return n.velicina == "protok" && n.vrsta == "satni" && protokIzVodostaja(n.izvor)
}

// praviloZaNiz javlja može li redak k popisa kvarova odvojiti zapise
// niza n, izravno ili preko vodostaja istog izvora.
func praviloZaNiz(n *niz, k pravilo) bool {
	if k.izvor != n.izvor {
		return false
	}
	return k.velicina == n.velicina || (k.velicina == "vodostaj" && pratiKvarVodostaja(n))
}

// praviloZaNizDirektno javlja primjenjuje li se redak k izravno na zapise
// niza n: iste veličine, ili vremenski redak vodostaja bez raspona
// vrijednosti za satni protok izračunat iz tog vodostaja.
func praviloZaNizDirektno(n *niz, k pravilo) bool {
	if k.izvor != n.izvor {
		return false
	}
	if k.velicina == n.velicina {
		return true
	}
	return k.velicina == "vodostaj" && k.najmanje == nil && k.najvise == nil && pratiKvarVodostaja(n)
}

// pravilaNiza izdvaja iz popisa letve retke koji se tiču baš ovog niza.
func pravilaNiza(n *niz) []pravilo {
	if jeKvar(n.izvor) {
		return nil
	}
	var moja []pravilo
	for _, k := range n.pravila {
		if praviloZaNizDirektno(n, k) {
			moja = append(moja, k)
		}
	}
	return moja
}

// citajKvarove čita ručni popis kvarova i popis koji piše program, i vraća
// ih zajedno po letvi. Nijedne datoteke ne mora biti; bez obje je nil.
//
// Stupci: letva;izvor;velicina;od;do;najmanje;najvise;napomena. Od i do su
// datum ili datum sa satom, onako kako stoje u izvornoj datoteci — u lokalnom
// satu za hrvatske izvore — a do uključuje cijeli dan kad sata nema. Prazno
// polje znači da s te strane granice nema. Stupci iza napomene se ne čitaju.
func citajKvarove(koren string) (map[string][]pravilo, error) {
	rucni, err := citajPopis(koren, datotekaKvarova)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", datotekaKvarova, err)
	}
	programa, err := citajPopis(koren, datotekaKvarovaPrograma)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", datotekaKvarovaPrograma, err)
	}
	for letva, p := range programa {
		if rucni == nil {
			rucni = map[string][]pravilo{}
		}
		rucni[letva] = append(rucni[letva], p...)
	}
	return rucni, nil
}

// citajPopis čita jedan popis kvarova iz korijena stabla; bez datoteke nil.
func citajPopis(koren, ime string) (map[string][]pravilo, error) {
	b, err := os.ReadFile(filepath.Join(koren, ime))
	if os.IsNotExist(err) {
		return nil, nil
	} else if err != nil {
		return nil, err
	}
	return procitajKvarove(bytes.NewReader(b))
}

// Greška popisa nije greška stabla: popis je zajednički svim letvama, pa bi
// jedan loš redak zaustavio sve letve do idućeg ulaganja. Ovako se gradnja
// ponavlja idući krug, a ispravak popisa pomaže odmah.
func procitajKvarove(r io.Reader) (map[string][]pravilo, error) {
	cr := csv.NewReader(r)
	cr.Comma = ';'
	cr.FieldsPerRecord = -1
	sve, err := cr.ReadAll()
	if err != nil {
		return nil, fmt.Errorf("popis kvarova: %w", err)
	}
	out := map[string][]pravilo{}
	for i, r := range sve {
		if i == 0 || strings.TrimSpace(strings.Join(r, "")) == "" {
			continue
		}
		letva, k, err := procitajKvar(r)
		if err != nil {
			return nil, fmt.Errorf("popis kvarova, redak %d: %w", i+1, err)
		}
		out[letva] = append(out[letva], k)
	}
	return out, nil
}

// procitajKvar čita jedan redak popisa.
func procitajKvar(r []string) (string, pravilo, error) {
	var k pravilo
	if len(r) < 5 {
		return "", k, fmt.Errorf("treba barem letva;izvor;velicina;od;do")
	}
	letva := strings.TrimSpace(strings.TrimPrefix(r[0], "\ufeff"))
	k.izvor, k.velicina = strings.TrimSpace(r[1]), strings.TrimSpace(r[2])
	if slices.Contains([]string{letva, k.izvor, k.velicina}, "") {
		return "", k, fmt.Errorf("letva, izvor i velicina ne smiju biti prazni")
	}
	if jeKvar(k.izvor) {
		return "", k, fmt.Errorf("izvor %q već je kvar; upiši izvor iz kojeg se odvaja", k.izvor)
	}
	if err := k.granice(r[3], r[4]); err != nil {
		return "", k, err
	}
	if err := k.raspon(nth(r, 5), nth(r, 6)); err != nil {
		return "", k, err
	}
	if k.bezGranica() {
		return "", k, fmt.Errorf("kvar bez vremena i bez vrijednosti odnio bi cijeli niz")
	}
	return letva, k, nil
}

func (k pravilo) bezGranica() bool {
	return k.od == 0 && k.do == 0 && k.najmanje == nil && k.najvise == nil
}

func (k *pravilo) granice(od, do string) error {
	zona := zonaIzvora(k.izvor)
	var err error
	if k.od, err = granica(od, zona, false); err != nil {
		return fmt.Errorf("od %q: %w", od, err)
	}
	if k.do, err = granica(do, zona, true); err != nil {
		return fmt.Errorf("do %q: %w", do, err)
	}
	if k.od != 0 && k.do != 0 && k.do < k.od {
		return fmt.Errorf("do je prije od")
	}
	return nil
}

func (k *pravilo) raspon(najmanje, najvise string) error {
	var err error
	if k.najmanje, err = brojIliNista(najmanje); err != nil {
		return fmt.Errorf("najmanje %q: %w", najmanje, err)
	}
	if k.najvise, err = brojIliNista(najvise); err != nil {
		return fmt.Errorf("najvise %q: %w", najvise, err)
	}
	return nil
}

// granica pretvara od ili do u sekunde UTC-a. Do bez sata vrijedi do kraja dana.
func granica(s string, zona *time.Location, kraj bool) (int64, error) {
	s = strings.TrimSpace(s)
	if s == "" {
		return 0, nil
	}
	for _, oblik := range []string{"2006-01-02 15:04:05", "2006-01-02 15:04"} {
		if t, err := time.ParseInLocation(oblik, s, zona); err == nil {
			return t.UTC().Unix(), nil
		}
	}
	t, err := time.ParseInLocation("2006-01-02", s, zona)
	if err != nil {
		return 0, fmt.Errorf("treba GGGG-MM-DD ili GGGG-MM-DD SS:MM")
	}
	if kraj {
		t = t.AddDate(0, 0, 1).Add(-time.Second)
	}
	return t.UTC().Unix(), nil
}

func brojIliNista(s string) (*float64, error) {
	s = strings.TrimSpace(s)
	if s == "" {
		return nil, nil
	}
	v, err := strconv.ParseFloat(strings.ReplaceAll(s, ",", "."), 64)
	if err != nil {
		return nil, err
	}
	return &v, nil
}

// predvidiKvarne dodaje u popis nizova one koji nastaju iz popisa kvarova, a
// datoteke nemaju. Bez toga bi ih provjera sirotana prijavila kao nizove kojima
// je nestala datoteka.
func predvidiKvarne(nizovi map[string]*niz, kvarovi map[string][]pravilo) {
	for _, n := range nizovi {
		if jeKvar(n.izvor) {
			continue
		}
		for _, k := range kvarovi[n.letva] {
			if !praviloZaNiz(n, k) {
				continue
			}
			kk := kljucNiza(n.letva, n.izvor+nastavakKvara, n.velicina, n.vrsta)
			if nizovi[kk] == nil {
				nizovi[kk] = &niz{sliv: n.sliv, letva: n.letva, izvor: n.izvor + nastavakKvara,
					velicina: n.velicina, vrsta: n.vrsta}
			}
			break
		}
	}
}

func kljucNiza(letva, izvor, velicina, vrsta string) string {
	return strings.Join([]string{letva, izvor, velicina, vrsta}, "|")
}

// dodajZateceneKvarne vraća u popis nizove -kvar koji stoje u arhivi, a ni
// datoteke ni retka u popisu kvarova više nemaju, dok im izvorni niz postoji.
// Takav je niz nastao iz popisa koji se u međuvremenu promijenio. Gradnja ga
// tada nađe prazna i makne, a retke vrati izvornom nizu; bez ovoga bi ostao
// u arhivi sa starim sadržajem i javljao se kao sirotan.
func dodajZateceneKvarne(db *sql.DB, nizovi map[string]*niz, nedostupni map[string]bool) error {
	rows, err := db.Query(`SELECT sliv, letva, izvor, velicina, vrsta FROM nizovi WHERE izvor LIKE '%` + nastavakKvara + `'`)
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() && err == nil {
		var n niz
		if err = rows.Scan(&n.sliv, &n.letva, &n.izvor, &n.velicina, &n.vrsta); err == nil && zatecen(nizovi, nedostupni, n) {
			nizovi[kljucNiza(n.letva, n.izvor, n.velicina, n.vrsta)] = &n
		}
	}
	if err == nil {
		err = rows.Err()
	}
	return err
}

// zatecen javlja je li niz -kvar iz arhive ostao bez datoteke i bez retka u
// popisu, dok mu se izvorni niz gradi.
func zatecen(nizovi map[string]*niz, nedostupni map[string]bool, n niz) bool {
	izvorni := strings.TrimSuffix(n.izvor, nastavakKvara)
	return nizovi[kljucNiza(n.letva, n.izvor, n.velicina, n.vrsta)] == nil && !nedostupni[n.izvor] &&
		nizovi[kljucNiza(n.letva, izvorni, n.velicina, n.vrsta)] != nil
}

// kvaroviGradnje čita popis kvarova i u popis nizova dodaje nizove -kvar koji
// iz njega nastaju ili su iz njega prije nastali, a ispravljenim nizovima
// retke po kojima gube odbijene vodostaje.
func kvaroviGradnje(db *sql.DB, koren string, nizovi map[string]*niz, nedostupni map[string]bool) (map[string][]pravilo, error) {
	if err := odbijeniIspravci(koren, nizovi); err != nil {
		return nil, err
	}
	kvarovi, err := citajKvarove(koren)
	if err != nil {
		return nil, err
	}
	predvidiKvarne(nizovi, kvarovi)
	return kvarovi, dodajZateceneKvarne(db, nizovi, nedostupni)
}

// redGradnje vraća ključeve nizova redom kojim se grade. Vodostaji idu
// prije ostalih veličina da sati izbačenog vodostaja stignu do protoka
// istog izvora, a nizovi -kvar idu zadnji jer se u njih slijeva ono što
// je popis kvarova izdvojio iz izvornih nizova.
func redGradnje(nizovi map[string]*niz) []string {
	var vodostaji, ostali, kvarni []string
	for k, n := range nizovi {
		switch {
		case jeKvar(n.izvor):
			kvarni = append(kvarni, k)
		case n.velicina == "vodostaj":
			vodostaji = append(vodostaji, k)
		default:
			ostali = append(ostali, k)
		}
	}
	sort.Strings(vodostaji)
	sort.Strings(ostali)
	sort.Strings(kvarni)
	return slices.Concat(vodostaji, ostali, kvarni)
}

// gradiNizove gradi nizove redom (redGradnje), a nizove koje popis kvarova
// cijele odvoji miče tek kad su svi prošli (makniOdvojeneNizove).
func gradiNizove(db *sql.DB, nizovi map[string]*niz, kvarovi map[string][]pravilo, promjene map[string][]promjena, iz *Izvjestaj, zapisi io.Writer) error {
	kljucevi := redGradnje(nizovi)
	var cijeli []NizUKvaru
	upisanoPo := make(map[string]int, len(kljucevi))
	for i, k := range kljucevi {
		n := nizovi[k]
		javi(zapisi, "upisujem "+n.letva+" · "+n.izvor+" · "+n.velicina, i, len(kljucevi))
		upisano, odvojen, err := gradiNiz(db, nizovi, k, kvarovi[n.letva], promjene[n.letva], zapisi)
		if err != nil {
			return fmt.Errorf("%s: %w", k, err)
		}
		cijeli = append(cijeli, odvojen...)
		upisanoPo[k] = upisano
		iz.Ocitanja += upisano
	}
	return makniOdvojeneNizove(db, upisanoUKvar(cijeli, upisanoPo), iz, zapisi)
}

// upisanoUKvar svakom nizu koji je cijeli otišao u kvar upiše koliko je
// zapisa upisano u njegov niz -kvar. Sirovih redaka zna biti više: retci
// dviju datoteka s istim trenutkom spoje se u jedan, a čišćenje makne
// šiljke. Nizovi -kvar grade se zadnji (redGradnje), pa su do ovdje svi
// upisani.
func upisanoUKvar(cijeli []NizUKvaru, upisanoPo map[string]int) []NizUKvaru {
	for i, c := range cijeli {
		cijeli[i].Zapisa = upisanoPo[kljucNiza(c.Letva, c.Izvor+nastavakKvara, c.Velicina, c.Vrsta)]
	}
	return cijeli
}

// gradiNiz čita jedan niz, predaje kvarove njegovu nizu -kvar i upisuje ga.
// Vraća koliko je zapisa upisano. Niz kojemu popis kvarova odvaja sve retke
// cijeli ide u -kvar i vraća se kao odvojen, a u arhivi ostaje dok ga
// gradnja ne makne (makniOdvojeneNizove).
func gradiNiz(db *sql.DB, nizovi map[string]*niz, k string, kv []pravilo, promjene []promjena, zapisi io.Writer) (int, []NizUKvaru, error) {
	n := nizovi[k]
	if jeKvar(n.izvor) && len(n.datoteke) == 0 && len(n.odvojeni) == 0 {
		return 0, nil, makniPrazanKvar(db, n, zapisi)
	}
	n.pravila = kv
	upisano, od, do, otisak, err := ubaci(db, n, promjene)
	if errors.Is(err, errNijedanRedak) && len(n.losi)+n.odbijeno > 0 {
		odvojen, err := ostaoPrazan(db, nizovi, n, zapisi)
		return 0, odvojen, err
	}
	predajKvaru(nizovi, n, zapisi)
	if err != nil {
		return 0, nil, err
	}
	_, _ = fmt.Fprintf(zapisi, "%-8s %-16s %-22s %-12s %-10s %8d  %s .. %s  %s\n",
		n.sliv, n.letva, n.izvor, n.velicina, n.vrsta, upisano, od, do, otisak[:8])
	return upisano, nil, nil
}

// ostaoPrazan zbrine niz kojemu popis kvarova nije ostavio nijedan redak:
// odvojeni retci idu u njegov niz -kvar, a on se vraća kao odvojen.
// Ispravljeni niz kojemu su svi vodostaji odbijeni nema što predati, pa se
// odmah makne iz arhive.
func ostaoPrazan(db *sql.DB, nizovi map[string]*niz, n *niz, zapisi io.Writer) ([]NizUKvaru, error) {
	if len(n.losi) == 0 {
		return nil, makniPrazan(db, n, "svi su njegovi vodostaji odbijeni", zapisi)
	}
	predajKvaru(nizovi, n, zapisi)
	return []NizUKvaru{{Letva: n.letva, Izvor: n.izvor, Velicina: n.velicina, Vrsta: n.vrsta}}, nil
}

// makniOdvojeneNizove miče iz arhive nizove kojima je popis kvarova odvojio
// sve retke (Odluke (17. 12. 2026.), Dunaföldvár). Retci su već upisani u
// njihove nizove -kvar, a spoj se poslije slaže bez njih; očitanja briše
// baza sama (ON DELETE CASCADE, uz foreign_keys iz AdresaZaPisanje).
// Brisanje ide tek kad su svi nizovi prošli, u jednoj transakciji: padne li
// kasniji niz, maknuti niz ostaje, a njegovi retci nisu ni u -kvar.
// Izvještaj i ispis dobiva samo niz koji je u arhivi doista bio. Datoteka u
// stablu ostaje kakva jest.
func makniOdvojeneNizove(db *sql.DB, cijeli []NizUKvaru, iz *Izvjestaj, zapisi io.Writer) error {
	var maknuti []NizUKvaru
	err := uTransakciji(db, func(q Izvrsitelj) error {
		for _, c := range cijeli {
			res, err := q.Exec(`DELETE FROM nizovi WHERE letva=? AND izvor=? AND velicina=? AND vrsta=?`,
				c.Letva, c.Izvor, c.Velicina, c.Vrsta)
			if err != nil {
				return err
			}
			n, _ := res.RowsAffected() // SQLite broj obrisanih redaka uvijek zna
			if n > 0 {
				maknuti = append(maknuti, c)
			}
		}
		return nil
	})
	if err == nil {
		iz.CijeliUKvar = append(iz.CijeliUKvar, maknuti...)
		for _, c := range maknuti {
			_, _ = fmt.Fprintf(zapisi, "%-8s %-16s %-22s %-12s %-10s sve odvojeno po popisu kvarova, niz maknut (%d zapisa)\n", // ispis gradnje je samo za čitanje
				"", c.Letva, c.Izvor, c.Velicina, c.Vrsta, c.Zapisa)
		}
	}
	return err
}

// predajKvaru seli ono što je čitanje izdvojilo iz niza u njegov niz -kvar.
func predajKvaru(nizovi map[string]*niz, n *niz, zapisi io.Writer) {
	if len(n.losi) == 0 {
		return
	}
	predajKvarVodostajaProtoku(nizovi, n)
	kk := kljucNiza(n.letva, n.izvor+nastavakKvara, n.velicina, n.vrsta)
	nizovi[kk].odvojeni = append(nizovi[kk].odvojeni, n.losi...)
	_, _ = fmt.Fprintf(zapisi, "%-8s %-16s %-22s odvojeno po popisu kvarova: %d zapisa\n",
		"", n.letva, n.izvor, len(n.losi))
	n.losi = nil
}

// predajKvarVodostajaProtoku bilježi sate u kojima je popis kvarova
// izdvojio vodostaj na satnom nizu protoka istog izvora, kad taj izvor
// protok daje iz svog vodostaja.
func predajKvarVodostajaProtoku(nizovi map[string]*niz, n *niz) {
	if n.velicina != "vodostaj" {
		return
	}
	p := nizovi[kljucNiza(n.letva, n.izvor, "protok", n.vrsta)]
	if p == nil || !pratiKvarVodostaja(p) {
		return
	}
	if p.kvarniVodostaj == nil {
		p.kvarniVodostaj = make(map[int64]bool, len(n.losi))
	}
	for _, z := range n.losi {
		p.kvarniVodostaj[z.t] = true
	}
}

// popisiSKvarovima popisuje datoteke stabla i dodaje nizove -kvar koji iz
// popisa kvarova nastaju, da ih provjera bez gradnje ne proglasi nizovima
// kojima je nestala datoteka.
func popisiSKvarovima(koren string) (map[string]*niz, error) {
	nizovi, err := popisi(koren, "")
	if err != nil {
		return nil, err
	}
	kvarovi, err := citajKvarove(koren)
	if err != nil {
		return nil, err
	}
	predvidiKvarne(nizovi, kvarovi)
	return nizovi, nil
}
