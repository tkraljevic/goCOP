package arhiva

// Maknute skupine i ugradnja koja čuva ono što paket ne nosi (Odluke
// (17. 12. 2026.)).
//
// Ugradnja paketa briše samo skupine nizova koje paket nosi. Skupina je izvor
// zajedno sa svojim nizovima -kvar i -ispravljeno, iste veličine i vrste. Niz
// koji primatelj ima, a paket ga ne nosi, ostaje: primatelj ga je možda sam
// sagradio, ili ga je dobio od drugog izdavatelja.
//
// Namjerno micanje zato mora putovati. Kad čovjek makne niz (MakniNiz) i u
// arhivi ne ostane nijedan niz te skupine, skupina se upisuje u popis
// maknutih. Popis ide u manifest paketa i u njegov potpis. Primatelj ga
// prepiše u svoj popis i šalje dalje kad sam izdaje, pa ga dobije i računalo
// koje je preskočilo izdanje u kojem je niz maknut. Zapis s popisa nestaje
// čim gradnja ili ugradnja skupinu opet upiše.
//
// Popis briše samo nizove koje je primatelj primio paketom i otad ih nije
// gradio, i to samo kad je paket iz kojeg su stigli nastao prije micanja.

import (
	"fmt"
	"strings"
	"time"
)

// shemaMaknutih je popis maknutih skupina. Izvor je osnovni, bez nastavaka
// -kvar i -ispravljeno; maknuto je trenutak micanja u UTC-u.
const shemaMaknutih = `
CREATE TABLE IF NOT EXISTS maknute_skupine (
  letva    TEXT NOT NULL,
  izvor    TEXT NOT NULL,
  velicina TEXT NOT NULL,
  vrsta    TEXT NOT NULL,
  maknuto  TEXT NOT NULL,
  PRIMARY KEY (letva, izvor, velicina, vrsta)
);`

// najviseMaknutih je granica popisa maknutih skupina u jednom paketu. Letva
// ima desetak skupina, pa je i tisuću više nego dosta.
const najviseMaknutih = 1000

// MaknutaSkupina je skupina nizova koju je čovjek namjerno maknuo iz arhive.
type MaknutaSkupina struct {
	Izvor    string `json:"izvor"`
	Velicina string `json:"velicina"`
	Vrsta    string `json:"vrsta"`
	Maknuto  string `json:"maknuto"` // RFC 3339, UTC
}

// osnovnaSkupina je skupina niza bez nastavaka -kvar i -ispravljeno, u bilo
// kojem redu: niz premješten u -kvar i ispravljeni niz idu sa svojim izvorom.
func osnovnaSkupina(izvor, velicina, vrsta string) skupinaNiza {
	for {
		o := strings.TrimSuffix(strings.TrimSuffix(izvor, NastavakIspravljeno), nastavakKvara)
		if o == izvor {
			return skupinaNiza{izvor, velicina, vrsta}
		}
		izvor = o
	}
}

// skupineNizova su skupine nizova iz paketa.
func skupineNizova(nizovi []nizUPaketu) map[skupinaNiza]bool {
	out := map[skupinaNiza]bool{}
	for _, n := range nizovi {
		out[osnovnaSkupina(n.Izvor, n.Velicina, n.Vrsta)] = true
	}
	return out
}

// provjeriMaknute odbija paket čiji popis maknutih nije ispravan.
func provjeriMaknute(m Manifest) error {
	if len(m.Maknuto) > najviseMaknutih {
		return fmt.Errorf("paket nosi %d maknutih skupina, a smije najviše %d", len(m.Maknuto), najviseMaknutih)
	}
	for _, s := range m.Maknuto {
		if err := s.provjeri(m.Letva); err != nil {
			return fmt.Errorf("paket: maknuta skupina: %w", err)
		}
	}
	return nil
}

func (s MaknutaSkupina) provjeri(letva string) error {
	if err := ProvjeriDjelove(letva, s.Izvor, s.Velicina, s.Vrsta); err != nil {
		return err
	}
	if osnovnaSkupina(s.Izvor, s.Velicina, s.Vrsta).izvor != s.Izvor {
		return fmt.Errorf("izvor %q nije osnovni izvor skupine", s.Izvor)
	}
	if t, err := time.Parse(time.RFC3339, s.Maknuto); err != nil || t.UTC().Format(time.RFC3339) != s.Maknuto {
		return fmt.Errorf("vrijeme micanja %q nije u obliku 2006-01-02T15:04:05Z", s.Maknuto)
	}
	return nil
}

// imaTablicu javlja postoji li tablica u arhivi.
func imaTablicu(q Izvrsitelj, ime string) (bool, error) {
	var n int
	err := q.QueryRow(`SELECT count(*) FROM sqlite_master WHERE type = 'table' AND name = ?`, ime).Scan(&n)
	return n > 0, err
}

// imaStupac javlja ima li tablica stupac.
func imaStupac(q Izvrsitelj, tablica, stupac string) (bool, error) {
	var n int
	err := q.QueryRow(`SELECT count(*) FROM pragma_table_info(?) WHERE name = ?`, tablica, stupac).Scan(&n)
	return n > 0, err
}

// dopuniPrimljen upisuje trenutak primanja nizovima koje je ugradio stariji
// program. Programi do 0.0.88 pri ugradnji su brisali cijelu letvu, a nizu
// su upisivali osvježeno jednako nastanku paketa. Stupac primljen nisu
// znali. Bez dopune bi takav niz popis maknutih smatrao vlastitim, a popis
// bez datoteke nizom sagrađenim ovdje. Koji je niz stigao zadnjim paketom i
// otad ga gradnja nije dirala kaže stigaoPaketom.
//
// Dopuna se radi svaki put kad se arhiva otvara za pisanje, ne samo kad se
// dodaje stupac. Računalo koje se vrati na stariji program i opet nadogradi
// ima iste takve nizove.
func dopuniPrimljen(q Izvrsitelj) error {
	if ima, err := imaTablicu(q, "nizovi"); !ima {
		return err
	}
	// Dopuna sheme je stupce nastanka i izdavatelja upravo dodala.
	if _, err := q.Exec(`UPDATE nizovi SET primljen = osvjezeno,
		primljen_od = (SELECT p.izdao FROM primljena_izdanja p WHERE p.letva = nizovi.letva)
		WHERE primljen = '' AND ` + stigaoPaketom("nizovi", true)); err != nil {
		return fmt.Errorf("trenutak primanja nizova starijeg programa: %w", err)
	}
	return nil
}

// stigaoPaketom je uvjet da je niz iz tablice t stigao zadnjim primljenim
// paketom letve i da ga gradnja otad nije dirala.
//
// Uz valjan nastanak paketa (0.0.88 i noviji, nastalo_otisak) nizu je
// osvježeno jednako nastanku. Niz sagrađen ovdje imao bi isto vrijeme samo
// slučajno, u istoj sekundi u kojoj je izdavatelj složio paket.
//
// Bez valjanog nastanka (0.0.87 i stariji, ili arhiva bez tih stupaca,
// nastanak false) niz je osvježen najkasnije u trenutku primanja. Ugradnja
// je tada brisala cijelu letvu, pa ništa vlastito starije od primanja nije
// moglo ostati, a gradnja poslije primanja ima kasnije vrijeme po istom satu.
//
// Osvježeno je tada nastanak paketa po satu izdavatelja, a primanje po satu
// primatelja. Kad je sat izdavatelja ispred više nego što je paket putovao,
// primljeni niz ovdje ostaje vlastit: popis maknutih ga ne briše, a popis
// nizova bez datoteke ga javlja. Razmak za razliku satova (razmakSata) se
// namjerno ne dodaje: vlastitu gradnju odmah nakon primanja označio bi kao
// primljenu, a takav niz popis maknutih briše.
func stigaoPaketom(t string, nastanak bool) string {
	uvjet := t + `.osvjezeno <= strftime('%Y-%m-%dT%H:%M:%SZ', p.primljeno)`
	if nastanak {
		uvjet = `CASE WHEN p.nastalo <> '' AND p.nastalo_otisak = p.otisak THEN p.nastalo = ` + t + `.osvjezeno
			ELSE ` + uvjet + ` END`
	}
	return `EXISTS (SELECT 1 FROM primljena_izdanja p WHERE p.letva = ` + t + `.letva AND ` + uvjet + `)`
}

// maknuteZaPaket je popis maknutih skupina letve za paket, poredan, bez
// skupina koje paket nosi. Arhiva bez popisa (stariji program) daje prazan
// popis.
func maknuteZaPaket(q Izvrsitelj, letva string, nizovi []nizUPaketu) ([]MaknutaSkupina, error) {
	if ima, err := imaTablicu(q, "maknute_skupine"); !ima {
		return nil, err
	}
	nosi := skupineNizova(nizovi)
	rows, err := q.Query(`SELECT izvor, velicina, vrsta, maknuto FROM maknute_skupine
		WHERE letva = ? ORDER BY izvor, velicina, vrsta`, letva)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []MaknutaSkupina
	for rows.Next() {
		var s MaknutaSkupina
		if err := rows.Scan(&s.Izvor, &s.Velicina, &s.Vrsta, &s.Maknuto); err != nil {
			return nil, err
		}
		if !nosi[osnovnaSkupina(s.Izvor, s.Velicina, s.Vrsta)] {
			out = append(out, s)
		}
	}
	return out, rows.Err()
}

// letvaSkupina je skupina nizova jedne letve.
type letvaSkupina struct {
	letva string
	skupinaNiza
}

// skupineLetvi su skupine iz tablice nizovi ili maknute_skupine, za jednu
// letvu ili za sve kad je samo prazno.
func skupineLetvi(q Izvrsitelj, tablica, samo string) (map[letvaSkupina]bool, error) {
	upit, args := `SELECT letva, izvor, velicina, vrsta FROM `+tablica, []any{}
	if samo != "" {
		upit, args = upit+` WHERE letva = ?`, append(args, samo)
	}
	rows, err := q.Query(upit, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[letvaSkupina]bool{}
	for rows.Next() {
		var letva, izvor, velicina, vrsta string
		if err := rows.Scan(&letva, &izvor, &velicina, &vrsta); err != nil {
			return nil, err
		}
		out[letvaSkupina{letva, osnovnaSkupina(izvor, velicina, vrsta)}] = true
	}
	return out, rows.Err()
}

// makniIzNizova briše niz iz tablice nizova i, kad u arhivi ne ostane
// nijedan niz njegove skupine, upisuje skupinu u popis maknutih.
func makniIzNizova(q Izvrsitelj, letva, izvor, velicina, vrsta string) error {
	if _, err := q.Exec(`DELETE FROM nizovi WHERE letva=? AND izvor=? AND velicina=? AND vrsta=?`,
		letva, izvor, velicina, vrsta); err != nil {
		return err
	}
	return zapamtiMaknutu(q, letva, osnovnaSkupina(izvor, velicina, vrsta))
}

// zapamtiMaknutu upisuje skupinu u popis maknutih, s trenutkom micanja, kad
// u arhivi više nema nijednog njezinog niza.
func zapamtiMaknutu(q Izvrsitelj, letva string, k skupinaNiza) error {
	// Arhivu koju je zadnji dirao stariji program nitko nije dopunio.
	if _, err := q.Exec(shemaMaknutih); err != nil {
		return fmt.Errorf("tablica maknutih skupina: %w", err)
	}
	ostale, err := skupineLetvi(q, "nizovi", letva)
	if err != nil || ostale[letvaSkupina{letva, k}] {
		return err
	}
	_, err = q.Exec(`INSERT INTO maknute_skupine (letva, izvor, velicina, vrsta, maknuto) VALUES (?,?,?,?,?)
		ON CONFLICT (letva, izvor, velicina, vrsta) DO UPDATE SET maknuto = excluded.maknuto`,
		letva, k.izvor, k.velicina, k.vrsta, time.Now().UTC().Format(time.RFC3339))
	return err
}

// primiMaknute prepisuje popis maknutih iz paketa u popis ove arhive. Kad je
// ista skupina maknuta više puta, vrijedi kasnije micanje.
func primiMaknute(q Izvrsitelj, letva string, popis []MaknutaSkupina) error {
	for _, s := range popis {
		if _, err := q.Exec(`INSERT INTO maknute_skupine (letva, izvor, velicina, vrsta, maknuto) VALUES (?,?,?,?,?)
			ON CONFLICT (letva, izvor, velicina, vrsta) DO UPDATE SET maknuto = max(maknuto, excluded.maknuto)`,
			letva, s.Izvor, s.Velicina, s.Vrsta, s.Maknuto); err != nil {
			return fmt.Errorf("upis maknute skupine %s: %w", s.Izvor, err)
		}
	}
	return nil
}

// zaboraviMaknutu skida skupinu s popisa maknutih. Zove se kad gradnja ili
// ugradnja skupinu opet upiše. Skupina koja samo postoji, a nitko je nije
// ponovno upisao, ostaje na popisu: primatelj ju je zadržao jer ju je sam
// sagradio ili primio poslije micanja.
func zaboraviMaknutu(q Izvrsitelj, letva string, k skupinaNiza) error {
	// Arhivu koju je zadnji dirao stariji program nitko nije dopunio.
	if _, err := q.Exec(shemaMaknutih); err != nil {
		return fmt.Errorf("tablica maknutih skupina: %w", err)
	}
	_, err := q.Exec(`DELETE FROM maknute_skupine WHERE letva=? AND izvor=? AND velicina=? AND vrsta=?`,
		letva, k.izvor, k.velicina, k.vrsta)
	return err
}

// zatecenNiz je niz koji arhiva drži prije ugradnje paketa.
type zatecenNiz struct {
	id                     int64
	izvor, velicina, vrsta string
	zapisa                 int
	// primljen je nastanak paketa iz kojeg je niz stigao; prazno za niz koji
	// je ovo računalo sagradilo samo. Gradnja mijenja osvjezeno, pa niz
	// kojem se ta dva razlikuju više nije onakav kakav je stigao.
	primljen, osvjezeno string
}

func (n zatecenNiz) skupina() skupinaNiza { return osnovnaSkupina(n.izvor, n.velicina, n.vrsta) }

// primljenPrije javlja je li niz stigao paketom koji je nastao prije micanja
// i otad ga ovo računalo nije gradilo. Satovi računala nisu isti, pa se
// micanje gleda s istim razmakom kao kod gradnje nakon primanja: paket je
// nastao poslije micanja tek kad je nastao više od razmakSata iza njega.
func (n zatecenNiz) primljenPrije(maknuto time.Time) bool {
	t, err := time.Parse(time.RFC3339, n.primljen)
	return err == nil && n.osvjezeno == n.primljen && !t.After(maknuto.Add(razmakSata))
}

// brise javlja briše li ugradnja paketa ovaj niz: paket nosi njegovu
// skupinu, ili je skupina na popisu maknutih, a niz je stigao prije micanja.
func (n zatecenNiz) brise(nosi map[skupinaNiza]bool, maknute map[skupinaNiza]time.Time) bool {
	k := n.skupina()
	if nosi[k] {
		return true
	}
	kad, maknuta := maknute[k]
	return maknuta && n.primljenPrije(kad)
}

// zateceniNizovi su nizovi letve koje arhiva drži.
func zateceniNizovi(q Izvrsitelj, letva string) ([]zatecenNiz, error) {
	return citajZatecene(q, `SELECT id, izvor, velicina, vrsta, zapisa, primljen, osvjezeno FROM nizovi n
		WHERE letva = ? ORDER BY id`, letva)
}

// citajZatecene čita nizove upitom koji vraća id, izvor, veličinu, vrstu,
// broj zapisa, trenutak primanja i osvježeno.
func citajZatecene(q Izvrsitelj, upit, letva string) ([]zatecenNiz, error) {
	rows, err := q.Query(upit, letva)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []zatecenNiz
	for rows.Next() {
		var n zatecenNiz
		if err := rows.Scan(&n.id, &n.izvor, &n.velicina, &n.vrsta, &n.zapisa, &n.primljen, &n.osvjezeno); err != nil {
			return nil, err
		}
		out = append(out, n)
	}
	return out, rows.Err()
}

// OdlazeciNiz je niz koji bi ugradnja paketa obrisala.
type OdlazeciNiz struct {
	Izvor, Velicina, Vrsta string
	Zapisa                 int
}

// Odlazak je ono što bi ugradnja paketa obrisala iz arhive.
type Odlazak struct {
	// Zamjena su nizovi skupina koje paket nosi, i vlastiti: paket ih
	// zamjenjuje svojima.
	Zamjena []OdlazeciNiz
	// Micanje su nizovi koje je ovo računalo dobilo paketom prije nego što
	// je njihova skupina negdje u mreži namjerno maknuta (popis maknutih).
	// Paket ih ne nosi, pa ih ništa ne zamjenjuje.
	Micanje []OdlazeciNiz
}

// Zapisa je broj zapisa u nizovima koje paket zamjenjuje.
func (o Odlazak) Zapisa() int {
	n := 0
	for _, z := range o.Zamjena {
		n += z.Zapisa
	}
	return n
}

// StoOdlazi kaže što bi ugradnja paketa s obrisala iz arhive, istim pravilom
// kao ugradnja (nizoviZaBrisanje), ali bez ikakve izmjene: pregled paketa
// arhivu čita vezom samo za čitanje. Arhivu koju ovaj program još nije
// dopunio čita onako kako bi je dopunio (dopuniPrimljen).
func StoOdlazi(q Izvrsitelj, s *Sadrzaj) (Odlazak, error) {
	letva := s.Manifest.Letva
	maknute, err := maknuteZaPregled(q, letva, s.Manifest.Maknuto)
	if err != nil {
		return Odlazak{}, err
	}
	nizovi, err := zateceniZaPregled(q, letva)
	if err != nil {
		return Odlazak{}, err
	}
	nosi := skupineNizova(s.nizovi)
	var o Odlazak
	for _, n := range nizovi {
		if !n.brise(nosi, maknute) {
			continue
		}
		odlazi := OdlazeciNiz{n.izvor, n.velicina, n.vrsta, n.zapisa}
		if nosi[n.skupina()] {
			o.Zamjena = append(o.Zamjena, odlazi)
		} else {
			o.Micanje = append(o.Micanje, odlazi)
		}
	}
	return o, nil
}

// maknuteZaPregled spaja popis maknutih ove arhive s popisom iz paketa. Kao
// i pri ugradnji (primiMaknute), vrijedi kasnije micanje.
func maknuteZaPregled(q Izvrsitelj, letva string, popis []MaknutaSkupina) (map[skupinaNiza]time.Time, error) {
	maknute := map[skupinaNiza]time.Time{}
	ima, err := imaTablicu(q, "maknute_skupine")
	if ima {
		maknute, err = maknuteLetve(q, letva)
	}
	if err != nil {
		return nil, err
	}
	for _, m := range popis {
		t, _ := time.Parse(time.RFC3339, m.Maknuto) // provjerio ga je provjeriManifest
		if k := (skupinaNiza{m.Izvor, m.Velicina, m.Vrsta}); t.After(maknute[k]) {
			maknute[k] = t
		}
	}
	return maknute, nil
}

// zateceniZaPregled su nizovi letve kao zateceniNizovi, s trenutkom primanja
// kakav bi upisala dopuna sheme. Arhiva koju je zadnji dirao stariji program
// nema stupac primljen, a možda ni stupce nastanka, a dopunu bez veze za
// pisanje nitko ne može upisati.
func zateceniZaPregled(q Izvrsitelj, letva string) ([]zatecenNiz, error) {
	primljen := "''"
	ima, err := imaStupac(q, "nizovi", "primljen")
	if err != nil {
		return nil, err
	}
	if ima {
		primljen = "n.primljen"
	}
	nastanak, err := imaNastanak(q)
	if err != nil {
		return nil, err
	}
	primljen = `CASE WHEN ` + primljen + ` = '' AND ` + stigaoPaketom("n", nastanak) +
		` THEN n.osvjezeno ELSE ` + primljen + ` END`
	return citajZatecene(q, `SELECT id, izvor, velicina, vrsta, zapisa, `+primljen+`, osvjezeno FROM nizovi n
		WHERE letva = ? ORDER BY id`, letva)
}

// maknuteLetve su maknute skupine letve s trenutkom micanja.
func maknuteLetve(q Izvrsitelj, letva string) (map[skupinaNiza]time.Time, error) {
	rows, err := q.Query(`SELECT izvor, velicina, vrsta, maknuto FROM maknute_skupine WHERE letva = ?`, letva)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[skupinaNiza]time.Time{}
	for rows.Next() {
		var s MaknutaSkupina
		if err := rows.Scan(&s.Izvor, &s.Velicina, &s.Vrsta, &s.Maknuto); err != nil {
			return nil, err
		}
		t, _ := time.Parse(time.RFC3339, s.Maknuto) // upisao ga je ovaj program ili ga je provjerio provjeriManifest
		out[skupinaNiza{s.Izvor, s.Velicina, s.Vrsta}] = t
	}
	return out, rows.Err()
}

// nizoviZaBrisanje su nizovi letve koje ugradnja paketa briše.
func nizoviZaBrisanje(q Izvrsitelj, letva string, nosi map[skupinaNiza]bool) ([]int64, error) {
	maknute, err := maknuteLetve(q, letva)
	if err != nil {
		return nil, err
	}
	nizovi, err := zateceniNizovi(q, letva)
	if err != nil {
		return nil, err
	}
	var ids []int64
	for _, n := range nizovi {
		if n.brise(nosi, maknute) {
			ids = append(ids, n.id)
		}
	}
	return ids, nil
}

// obrisiNizove briše nizove s očitanjima.
func obrisiNizove(q Izvrsitelj, ids []int64) error {
	for _, id := range ids {
		for _, upit := range []string{`DELETE FROM ocitanja WHERE niz = ?`, `DELETE FROM nizovi WHERE id = ?`} {
			if _, err := q.Exec(upit, id); err != nil {
				return err
			}
		}
	}
	return nil
}

// zaboraviNosene skida s popisa maknutih skupine koje paket nosi: ugradnja
// ih je upravo opet upisala.
func zaboraviNosene(q Izvrsitelj, letva string, nosi map[skupinaNiza]bool) error {
	for k := range nosi {
		if err := zaboraviMaknutu(q, letva, k); err != nil {
			return err
		}
	}
	return nil
}

// brisanjeDodatakaLetve briše krivulje, profile i promjene kote letve. Njih
// paket i dalje zamjenjuje cijele.
var brisanjeDodatakaLetve = []string{
	`DELETE FROM hq_odsjecci WHERE krivulja IN (SELECT id FROM hq_krivulje WHERE letva = ?)`,
	`DELETE FROM hq_krivulje WHERE letva = ?`,
	`DELETE FROM profil_tocke WHERE profil IN (SELECT id FROM profili WHERE letva = ?)`,
	`DELETE FROM profili WHERE letva = ?`,
	`DELETE FROM promjene_kote WHERE letva = ?`,
}

// ocistiZaPaket briše ono što paket zamjenjuje: nizove skupina koje nosi,
// primljene nizove skupina s popisa maknutih, krivulje, profile, promjene
// kote i spoj letve. Popis maknutih iz paketa prije toga prepiše u svoj.
// Ostali nizovi letve ostaju.
func ocistiZaPaket(q Izvrsitelj, s *Sadrzaj) (porijekla, error) {
	letva := s.Manifest.Letva
	if err := primiMaknute(q, letva, s.Manifest.Maknuto); err != nil {
		return nil, err
	}
	p, err := porijeklaNizova(q, letva)
	if err != nil {
		return nil, err
	}
	nosi := skupineNizova(s.nizovi)
	ids, err := nizoviZaBrisanje(q, letva, nosi)
	if err != nil {
		return nil, err
	}
	return p, obrisiZaPaket(q, letva, ids, nosi)
}

// obrisiZaPaket briše nizove ids i dodatke letve, a nošene skupine skida s
// popisa maknutih.
func obrisiZaPaket(q Izvrsitelj, letva string, ids []int64, nosi map[skupinaNiza]bool) error {
	if err := obrisiNizove(q, ids); err != nil {
		return err
	}
	if err := zaboraviNosene(q, letva, nosi); err != nil {
		return err
	}
	for _, upit := range brisanjeDodatakaLetve {
		if _, err := q.Exec(upit, letva); err != nil {
			return err
		}
	}
	_, err := pisacNakonBrisanja(q, letva, "")
	return err
}

// porijekloNiza je otisak primljenog niza i računalo koje ga je izdalo.
type porijekloNiza struct{ otisak, izdao string }

// porijekla su porijekla nizova letve koji su stigli paketom i otad ih
// nitko nije gradio, po nizu (izvor, veličina, vrsta).
type porijekla map[skupinaNiza]porijekloNiza

// porijeklaNizova čita porijekla nizova letve prije ugradnje paketa.
func porijeklaNizova(q Izvrsitelj, letva string) (porijekla, error) {
	rows, err := q.Query(`SELECT izvor, velicina, vrsta, otisak, primljen_od FROM nizovi
		WHERE letva = ? AND primljen <> '' AND primljen = osvjezeno AND otisak <> '' AND primljen_od <> ''`, letva)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	p := porijekla{}
	for rows.Next() {
		var k skupinaNiza
		var z porijekloNiza
		if err := rows.Scan(&k.izvor, &k.velicina, &k.vrsta, &z.otisak, &z.izdao); err != nil {
			return nil, err
		}
		p[k] = z
	}
	return p, rows.Err()
}

// izdavatelj je računalo koje se upisuje nošenom nizu n uz paket izdavatelja
// izdao. Kad je primatelj isti niz, istog sadržaja, već primio od nekoga
// drugog, ostaje taj: posrednik koji tuđi niz samo prenese nije njegov
// izdavatelj, pa ga poslije ne smije ni skratiti (GubitakUArhivi).
func (p porijekla) izdavatelj(n nizUPaketu, izdao string) string {
	if z, ok := p[skupinaNiza{n.Izvor, n.Velicina, n.Vrsta}]; ok && z.otisak == n.Otisak {
		return z.izdao
	}
	return izdao
}
