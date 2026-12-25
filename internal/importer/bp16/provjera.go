package bp16

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"reflect"
	"strings"
)

// Provjera izvoza prije uvoza. Svaka naredba prvo pročita i provjeri sve
// svoje zbirke, a tek onda upisuje. Izvoz bez jedne zbirke, bez stupca ili s
// krivim podatkom tako stane prije prvog upisa i kaže što treba popraviti.

// zbirka opisuje što uvoz traži od jedne zbirke stare evidencije
type zbirka struct {
	ime       string
	kljuc     string     // stupac s oznakom zapisa; prazno kad se oznaka ne koristi
	obavezni  []string   // stupci koje mora imati svaki zapis, makar prazne (null)
	ocekivani []string   // stupci bez kojih se dio podataka ne prenese; za njih se upozori
	redak     func() any // oblik zapisa, za provjeru vrsta podataka
	bezNje    string     // što izostane kad je nema, a uvoz bez nje je dopušten zastavicom
}

const (
	zbirkaKorisnika = "directus_users"
	zbirkaVremena   = "vrijeme_za_list"
)

// zbirke po naredbama, redom kojim ih uvoz čita
var (
	zbirkeOcitanja = []zbirka{
		{ime: "crpne_stanice", kljuc: "id", obavezni: []string{"naziv"},
			ocekivani: []string{"status", "kapacitet", "rad", "zaustavljanje", "nula_letve"}, redak: noviRedak[lookupRow]},
		{ime: "ustave", kljuc: "id", obavezni: []string{"naziv"}, ocekivani: []string{"status"}, redak: noviRedak[lookupRow]},
		{ime: "vodomjerna_letva", kljuc: "id", obavezni: []string{"naziv"}, redak: noviRedak[lookupRow]},
		{ime: "vodostaji_na_crpnim_stanicama", kljuc: "id",
			obavezni:  []string{"crpna_stanica", "datum", "vrijeme", "vodostaj"},
			ocekivani: []string{"stanje_cs", "ag_1", "ag_2", "ag_3", "napomena", "date_created"}, redak: noviRedak[csRow]},
		{ime: "vodostaji_na_ustavama", kljuc: "id",
			obavezni:  []string{"ustava", "datum", "vrijeme", "vodostaj_uzvodni", "vodostaj_nizvodni"},
			ocekivani: []string{"zapornica", "napomena", "date_created"}, redak: noviRedak[ustavaRow]},
		{ime: "ostali_vodostaji", kljuc: "id",
			obavezni:  []string{"vodomjer", "datum", "vrijeme", "vodostaj"},
			ocekivani: []string{"napomena", "date_created"}, redak: noviRedak[ostaliRow]},
	}
	korisniciPoImenu = zbirka{ime: zbirkaKorisnika, kljuc: "id", obavezni: []string{"first_name", "last_name"}, redak: noviRedak[userRow]}
	vrijemeLista     = zbirka{ime: zbirkaVremena, obavezni: []string{"datum", "vrijeme_opisno", "vodostaji_opisno"}, ocekivani: []string{"vrijeme"}, redak: noviRedak[weatherRow],
		bezNje: "listovi ostaju bez vremena i vodostaja iz evidencije"}
	zbirkeObilazaka = []zbirka{
		korisniciPoImenu,
		{ime: "evidencije_obilaska", kljuc: "id_obilasci",
			obavezni:  []string{"status", "dodijeljeno", "datum", "opis_aktivnosti", "napomena"},
			ocekivani: []string{"foto_1", "foto_2", "foto_3", "user_created", "date_created", "vrijeme_od", "vrijeme_do", "udaljenost", "lokacija"}, redak: noviRedak[obilazakRow]},
		vrijemeLista,
	}
	zbirkePrijava = []zbirka{
		korisniciPoImenu,
		{ime: "vode", kljuc: "id", obavezni: []string{"voda"}, redak: noviRedak[vodaRow]},
		{ime: "obavijesti_sa_terena", kljuc: "id",
			obavezni:  []string{"status", "date_created", "user_created", "vodocuvarsko_podrucje", "vrsta_dokumenta", "naslov", "opis"},
			ocekivani: []string{"slika_1", "slika_2", "slika_3", "datoteka", "date_updated", "cuvarnica", "Konstrukcijski_element", "vaznost_objekta", "naziv_vodotoka", "lokacija"},
			redak:     noviRedak[obavijestRow]},
	}
	zbirkeDnevnika = []zbirka{
		{ime: "vode", kljuc: "id", obavezni: []string{"voda"}, ocekivani: []string{"vrsta", "red", "stavka", "program_radova"}, redak: noviRedak[vodaRow]},
		// po adresi se zna je li upis nadzora ili izvođača
		{ime: zbirkaKorisnika, kljuc: "id", obavezni: []string{"first_name", "last_name", "email"}, redak: noviRedak[userRow]},
		vrijemeLista,
		zbirkaStavki("a02_stavke"), zbirkaRadova("a02_evidencija_radova"),
		zbirkaStavki("a03_stavke"), zbirkaRadova("a03_evidencija_radova"),
	}
)

func zbirkaStavki(ime string) zbirka {
	return zbirka{ime: ime, kljuc: "id_stavke", obavezni: []string{"voda"}, redak: noviRedak[stavkaRow]}
}

func zbirkaRadova(ime string) zbirka {
	return zbirka{ime: ime, kljuc: "id", obavezni: []string{"datum", "naziv_vode", "upis", "user_created"},
		ocekivani: []string{"lokacija", "date_created"}, redak: noviRedak[evRow]}
}

func noviRedak[T any]() any { return new(T) }

// procitano su zapisi po zbirkama, pročitani i provjereni prije prvog
// upisa. Uvoz dalje čita samo njih, a izvor više ne pita.
type procitano map[string][]any

// redovi su zapisi zbirke u obliku koji joj je zadan u opisu (redak)
func redovi[T any](p procitano, ime string) []T {
	out := make([]T, len(p[ime]))
	for i, r := range p[ime] {
		out[i] = *r.(*T)
	}
	return out
}

// procitaj čita i provjerava sve zbirke jedne naredbe. Greške skuplja po
// zbirkama, pa se jednim pokretanjem vidi sve što izvozu nedostaje.
// Upozorenja ne prekidaju uvoz. Zbirke vremena smije ne biti samo kad je to
// izričito dopušteno (bezVremena).
func procitaj(ctx context.Context, src Source, zbirke []zbirka, bezVremena bool) (procitano, []string, error) {
	p := procitano{}
	var upozorenja []string
	var greske []error
	for _, z := range zbirke {
		zapisi, err := zapisiZbirke(ctx, src, z.ime)
		if err != nil && z.bezNje != "" {
			if bezVremena {
				upozorenja = append(upozorenja, fmt.Sprintf("zbirka %s nije pročitana (%v): %s", z.ime, err, z.bezNje))
				continue
			}
			err = fmt.Errorf("%w. Bez zbirke %s %s, i to se poslije ne dopunjava. Ako je nemaš odakle uzeti, dodaj zastavicu -bp16-bez-vremena", err, z.ime, z.bezNje)
		}
		var u []string
		if err == nil {
			p[z.ime], u, err = z.provjeri(zapisi)
		}
		if err != nil {
			greske = append(greske, err)
		}
		upozorenja = append(upozorenja, u...)
	}
	return p, upozorenja, errors.Join(greske...)
}

// zapisiZbirke čita zbirku iz izvora; korisnike izvor daje posebno
func zapisiZbirke(ctx context.Context, src Source, ime string) ([]json.RawMessage, error) {
	if ime != zbirkaKorisnika {
		return src.Items(ctx, ime)
	}
	us, ok := src.(UserSource)
	if !ok {
		return nil, errors.New("korisnici: izvor ih ne daje")
	}
	zapisi, err := us.Users(ctx)
	if err != nil {
		return nil, fmt.Errorf("korisnici: %w", err)
	}
	return zapisi, nil
}

// provjeri pregleda i pročita sve zapise zbirke; greška kaže zbirku, zapis i
// što s njim nije u redu
func (z zbirka) provjeri(zapisi []json.RawMessage) ([]any, []string, error) {
	oznake, stupci := map[string]int{}, map[string]bool{}
	out := make([]any, len(zapisi))
	for i, r := range zapisi {
		polja, err := z.polja(r)
		if err == nil {
			err = z.oznaka(polja[z.kljuc], i+1, oznake)
		}
		if err == nil {
			out[i] = z.redak()
			err = opisVrste(json.Unmarshal(r, out[i]))
		}
		if err != nil {
			return nil, nil, fmt.Errorf("zbirka %s, %d. zapis%s: %w", z.ime, i+1, z.opisOznake(polja), err)
		}
		for s := range polja {
			stupci[s] = true
		}
	}
	return out, z.upozorenja(len(zapisi), stupci), nil
}

// polja rastavlja zapis na stupce i traži obavezne
func (z zbirka) polja(r json.RawMessage) (map[string]json.RawMessage, error) {
	var polja map[string]json.RawMessage
	if err := json.Unmarshal(r, &polja); err != nil || polja == nil {
		return nil, errors.New("nije zapis sa stupcima")
	}
	for _, s := range append([]string{z.kljuc}, z.obavezni...) {
		if _, ima := polja[s]; !ima && s != "" {
			return polja, fmt.Errorf("nema stupca %s. Izvezi zbirku ponovno, sa svim stupcima", s)
		}
	}
	return polja, nil
}

// oznaka provjerava oznaku n-tog zapisa: po njoj ponovljeni uvoz zna što je
// već prenio, pa mora postojati i biti jedina
func (z zbirka) oznaka(vrijednost json.RawMessage, n int, vidjene map[string]int) error {
	if z.kljuc == "" {
		return nil
	}
	o := string(bytes.TrimSpace(vrijednost))
	if o == "0" || o == "null" || o == `""` {
		return fmt.Errorf("stupac %s je prazan ili 0", z.kljuc)
	}
	if prvi, ima := vidjene[o]; ima {
		return fmt.Errorf("oznaka se ponavlja, istu ima %d. zapis", prvi)
	}
	vidjene[o] = n
	return nil
}

// opisOznake je oznaka zapisa za poruku; prazno kad je nema
func (z zbirka) opisOznake(polja map[string]json.RawMessage) string {
	o := polja[z.kljuc]
	if len(o) == 0 {
		return ""
	}
	return fmt.Sprintf(" (%s %s)", z.kljuc, o)
}

// upozorenja su stupci kojih u zbirci nema i broj zapisa koji izgleda kao
// da je izvoz odrezan
func (z zbirka) upozorenja(n int, stupci map[string]bool) []string {
	if n == 0 {
		return []string{fmt.Sprintf("zbirka %s je prazna", z.ime)}
	}
	var out []string
	if izgledaOdrezano(n) {
		out = append(out, fmt.Sprintf("zbirka %s ima točno %d zapisa. Provjeri nije li izvoz odrezan", z.ime, n))
	}
	var nema []string
	for _, s := range z.ocekivani {
		if !stupci[s] {
			nema = append(nema, s)
		}
	}
	if len(nema) > 0 {
		out = append(out, fmt.Sprintf("zbirka %s nema stupce %s, pa se ti podaci ne prenose", z.ime, strings.Join(nema, ", ")))
	}
	return out
}

// izgledaOdrezano javlja je li broj zapisa okrugao kao ograničenje izvoza:
// 100, 250, 500, 1000, 5000, 10000 i slično
func izgledaOdrezano(n int) bool {
	if n < 100 {
		return false
	}
	for n%10 == 0 {
		n /= 10
	}
	return n == 1 || n == 5 || n == 25
}

// trebaVrstu je naziv vrste podatka koju stupac prima
func trebaVrstu(k reflect.Kind) string {
	switch k {
	case reflect.Int:
		return "cijeli broj"
	case reflect.String:
		return "tekst"
	}
	return "cijeli zapis"
}

// vrsteJSON su nazivi vrsta podataka u izvozu za poruku o grešci
var vrsteJSON = map[string]string{
	"string": "tekst", "bool": "da ili ne", "object": "cijeli zapis", "array": "popis",
}

// opisVrste prevodi grešku krive vrste podatka: koji stupac, što u njemu
// piše i što treba
func opisVrste(err error) error {
	var t *json.UnmarshalTypeError
	if !errors.As(err, &t) {
		return err
	}
	pise, ima := vrsteJSON[t.Value]
	if !ima {
		pise = strings.Replace(t.Value, "number", "broj", 1)
	}
	return fmt.Errorf("u stupcu %s piše %s, a treba %s", t.Field, pise, trebaVrstu(t.Type.Kind()))
}

// ocistiIzvoz prihvaća datoteku s oznakom BOM na početku i s omotačem
// {"data": […]}, kakav daje Directusovo sučelje za programe
func ocistiIzvoz(raw []byte) []byte {
	raw = bytes.TrimSpace(bytes.TrimPrefix(raw, []byte("\xef\xbb\xbf")))
	if !bytes.HasPrefix(raw, []byte("{")) {
		return raw
	}
	var omotac struct {
		Data json.RawMessage `json:"data"`
	}
	if json.Unmarshal(raw, &omotac) != nil || omotac.Data == nil {
		return raw
	}
	return omotac.Data
}
